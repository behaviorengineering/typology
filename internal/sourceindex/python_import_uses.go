package sourceindex

import (
	"sort"
	"strings"

	"github.com/tamnd/gopapy/v2/parser2"
)

// pyTypeChecking is the flag whose if block holds imports only the type
// checker runs.
const pyTypeChecking = "TYPE_CHECKING"

// pySelf is the name a method's first parameter goes by.
const pySelf = "self"

// pyImportKey is one import as a file writes it: `from module import name`,
// or `import module` with an empty name. Level counts the leading dots of a
// relative import.
type pyImportKey struct {
	module string
	level  int
	name   string
}

// pyEntityUse is how a file uses one imported entity: as a value, in an
// annotation, and the members it reads on it or on a parameter, variable or
// attribute of that type.
type pyEntityUse struct {
	value, typed bool
	members      map[string]struct{}
}

func (u *pyEntityUse) addMember(m string) {
	if u.members == nil {
		u.members = map[string]struct{}{}
	}
	u.members[m] = struct{}{}
}

// pyRawUse is what a package's files use through one import, before the
// import graph knows which package it lands on. The field self is the
// binding itself, read when the import names a class, function or instance.
// The field attrs holds the attributes read on the binding, read when it
// names a module. The flag typeOnly marks an import under if TYPE_CHECKING:,
// every use of which is a type use.
type pyRawUse struct {
	self     pyEntityUse
	attrs    map[string]*pyEntityUse
	typeOnly bool
}

func (r *pyRawUse) attr(name string) *pyEntityUse {
	if r.attrs == nil {
		r.attrs = map[string]*pyEntityUse{}
	}
	u := r.attrs[name]
	if u == nil {
		u = &pyEntityUse{}
		r.attrs[name] = u
	}
	return u
}

// pyBinding is one local name an import binds in a file. A plain
// `import a.b` binds a, and modules lists every module imported under it.
type pyBinding struct {
	key      pyImportKey
	modules  []string
	typeOnly bool
}

// pyTypeRef is an imported type: an entity of one import, such as Runtime in
// `from shop.runtime import Runtime`, or rt.Runtime after an import bound
// to rt.
type pyTypeRef struct {
	key pyImportKey
	// attr is the type's name read on a module binding, or empty when the
	// binding is the type itself.
	attr string
}

// pyFileUses reads what one Python file uses from each of its imports.
type pyFileUses struct {
	uses     map[pyImportKey]*pyRawUse
	bindings map[string]*pyBinding
	// locals and selfAttrs map parameters, annotated variables and self
	// attributes to the imported type they are declared with.
	locals    map[string]pyTypeRef
	selfAttrs map[string]pyTypeRef
}

// collectPythonImportUses adds what one parsed file uses from each of its
// imports to uses. It reads imports anywhere in the file, including inside
// functions and under if TYPE_CHECKING:. Names come from the syntax alone,
// so a local that shadows an import still counts as a use of it.
func collectPythonImportUses(mod *parser2.Module, uses map[pyImportKey]*pyRawUse) {
	if mod == nil {
		return
	}
	f := &pyFileUses{
		uses:      uses,
		bindings:  map[string]*pyBinding{},
		locals:    map[string]pyTypeRef{},
		selfAttrs: map[string]pyTypeRef{},
	}
	f.bindStmts(mod.Body, false)
	if len(f.bindings) == 0 {
		return
	}
	for _, b := range f.bindings {
		if b.key.name != "" {
			f.use(b.key).typeOnly = f.use(b.key).typeOnly || b.typeOnly
		}
	}
	f.stmts(mod.Body)
}

func (f *pyFileUses) use(key pyImportKey) *pyRawUse {
	u := f.uses[key]
	if u == nil {
		u = &pyRawUse{}
		f.uses[key] = u
	}
	return u
}

// bindStmts records the bindings every import statement in stmts makes,
// including those in nested blocks and definitions.
func (f *pyFileUses) bindStmts(stmts []parser2.Stmt, typeOnly bool) {
	for _, st := range stmts {
		switch n := st.(type) {
		case *parser2.Import:
			for _, a := range n.Names {
				f.bindImport(strings.TrimSpace(a.Name), a.Asname, typeOnly)
			}
		case *parser2.ImportFrom:
			for _, a := range n.Names {
				if a.Name == "*" {
					continue
				}
				local := a.Name
				if a.Asname != "" {
					local = a.Asname
				}
				f.bindings[local] = &pyBinding{key: pyImportKey{module: strings.TrimSpace(n.Module), level: n.Level, name: a.Name}, typeOnly: typeOnly}
			}
		case *parser2.If:
			f.bindStmts(n.Body, typeOnly || nameLooksLike(n.Test, pyTypeChecking))
			f.bindStmts(n.Orelse, typeOnly)
		case *parser2.FunctionDef:
			f.bindStmts(n.Body, typeOnly)
		case *parser2.AsyncFunctionDef:
			f.bindStmts(n.Body, typeOnly)
		case *parser2.ClassDef:
			f.bindStmts(n.Body, typeOnly)
		default:
			for _, body := range nestedPythonBodies(st) {
				f.bindStmts(body, typeOnly)
			}
		}
	}
}

// bindImport records `import a.b` under a, or `import a.b as m` under m.
func (f *pyFileUses) bindImport(module, alias string, typeOnly bool) {
	key := pyImportKey{module: module}
	if alias != "" {
		f.bindings[alias] = &pyBinding{key: key, typeOnly: typeOnly}
		f.use(key).typeOnly = f.use(key).typeOnly || typeOnly
		return
	}
	first, _, _ := strings.Cut(module, ".")
	b := f.bindings[first]
	if b == nil || b.modules == nil {
		b = &pyBinding{typeOnly: typeOnly}
		f.bindings[first] = b
	}
	b.modules = append(b.modules, module)
	f.use(key).typeOnly = f.use(key).typeOnly || typeOnly
}

func (f *pyFileUses) stmts(stmts []parser2.Stmt) {
	for _, st := range stmts {
		f.stmt(st)
	}
}

func (f *pyFileUses) stmt(st parser2.Stmt) {
	switch n := st.(type) {
	case *parser2.FunctionDef:
		f.funcDef(n.DecoratorList, n.Args, n.Returns, n.Body)
	case *parser2.AsyncFunctionDef:
		f.funcDef(n.DecoratorList, n.Args, n.Returns, n.Body)
	case *parser2.ClassDef:
		f.exprs(n.DecoratorList, false)
		f.exprs(n.Bases, false)
		for _, kw := range n.Keywords {
			f.expr(kw.Value, false)
		}
		f.stmts(n.Body)
	case *parser2.AnnAssign:
		f.expr(n.Annotation, true)
		f.expr(n.Value, false)
		f.noteCreated([]parser2.Expr{n.Target}, n.Value)
		f.noteAnnotated(n.Target, n.Annotation)
	case *parser2.Assign:
		f.expr(n.Value, false)
		f.targets(n.Targets)
		f.noteSelfCopy(n.Targets, n.Value)
		f.noteCreated(n.Targets, n.Value)
	default:
		f.stmtExprs(st)
	}
}

// stmtExprs walks the expressions and nested bodies of a statement that
// binds nothing typology follows.
func (f *pyFileUses) stmtExprs(st parser2.Stmt) {
	switch n := st.(type) {
	case *parser2.ExprStmt:
		f.expr(n.Value, false)
	case *parser2.AugAssign:
		f.expr(n.Target, false)
		f.expr(n.Value, false)
	case *parser2.Return:
		f.expr(n.Value, false)
	case *parser2.Raise:
		f.expr(n.Exc, false)
		f.expr(n.Cause, false)
	case *parser2.Assert:
		f.expr(n.Test, false)
		f.expr(n.Msg, false)
	case *parser2.Delete:
		f.exprs(n.Targets, false)
	case *parser2.If:
		f.expr(n.Test, false)
		f.stmts(n.Body)
		f.stmts(n.Orelse)
	case *parser2.While:
		f.expr(n.Test, false)
	case *parser2.For:
		f.expr(n.Target, false)
		f.expr(n.Iter, false)
	case *parser2.AsyncFor:
		f.expr(n.Target, false)
		f.expr(n.Iter, false)
	case *parser2.With:
		for _, item := range n.Items {
			f.expr(item.ContextExpr, false)
		}
	case *parser2.AsyncWith:
		for _, item := range n.Items {
			f.expr(item.ContextExpr, false)
		}
	case *parser2.Try:
		for _, h := range n.Handlers {
			if h != nil {
				f.expr(h.Type, false)
			}
		}
	case *parser2.Match:
		f.expr(n.Subject, false)
	}
	for _, body := range nestedPythonBodies(st) {
		f.stmts(body)
	}
}

func (f *pyFileUses) funcDef(decorators []parser2.Expr, args *parser2.Arguments, returns parser2.Expr, body []parser2.Stmt) {
	f.exprs(decorators, false)
	if args != nil {
		for _, a := range pyArgs(args) {
			f.expr(a.Annotation, true)
			if ref, ok := f.typeRef(a.Annotation); ok {
				f.locals[a.Name] = ref
			}
		}
		f.exprs(args.Defaults, false)
		f.exprs(args.KwOnlyDef, false)
	}
	f.expr(returns, true)
	f.stmts(body)
}

func pyArgs(a *parser2.Arguments) []*parser2.Arg {
	out := make([]*parser2.Arg, 0, len(a.PosOnly)+len(a.Args)+len(a.KwOnly)+2)
	out = append(out, a.PosOnly...)
	out = append(out, a.Args...)
	out = append(out, a.KwOnly...)
	for _, extra := range []*parser2.Arg{a.Vararg, a.Kwarg} {
		if extra != nil {
			out = append(out, extra)
		}
	}
	return out
}

// noteAnnotated records `x: Runtime = ...` and `self.rt: Runtime = ...`. A
// bare name in a class body, such as `rt: Runtime`, is a field read later
// as self.rt, so it goes in both maps.
func (f *pyFileUses) noteAnnotated(target, annotation parser2.Expr) {
	ref, ok := f.typeRef(annotation)
	if !ok {
		return
	}
	switch t := target.(type) {
	case *parser2.Name:
		f.locals[t.Id] = ref
		f.selfAttrs[t.Id] = ref
	case *parser2.Attribute:
		if root, ok := t.Value.(*parser2.Name); ok && root.Id == pySelf {
			f.selfAttrs[t.Attr] = ref
		}
	}
}

// targets walks the targets of an assignment. A subscript target such as
// container[Db] = db reads __setitem__ on what it indexes.
func (f *pyFileUses) targets(targets []parser2.Expr) {
	for _, t := range targets {
		sub, ok := t.(*parser2.Subscript)
		if !ok {
			f.expr(t, false)
			continue
		}
		f.subscript(sub, pySetItem)
	}
}

// pyGetItem and pySetItem are the members a subscript reads, such as
// container[Db] and container[Db] = db.
const (
	pyGetItem = "__getitem__"
	pySetItem = "__setitem__"
)

// subscript records a subscript read or store on an instance: an imported
// one, or a variable or self attribute of an imported type. The index is
// walked as usual.
func (f *pyFileUses) subscript(n *parser2.Subscript, member string) {
	switch v := n.Value.(type) {
	case *parser2.Name:
		f.readInstance(v.Id, nil, member)
	case *parser2.Attribute:
		if root, attrs := pyChain(v); root != "" {
			f.readInstance(root, attrs, member)
		} else {
			f.expr(v, false)
		}
	default:
		f.expr(n.Value, false)
	}
	f.expr(n.Slice, false)
}

// readInstance records member on the instance root.attrs names: an entity a
// from import brings in, or a typed local or self attribute. Other chains,
// such as a module attribute, are read without the member.
func (f *pyFileUses) readInstance(root string, attrs []string, member string) {
	if b, ok := f.bindings[root]; ok {
		if b.modules == nil && b.key.name != "" && len(attrs) == 0 {
			f.readBinding(b, []string{member}, false)
			return
		}
		f.readBinding(b, attrs, false)
		return
	}
	switch {
	case root == pySelf && len(attrs) == 1:
		if ref, ok := f.selfAttrs[attrs[0]]; ok {
			f.readType(ref, member)
		}
	case len(attrs) == 0:
		if ref, ok := f.locals[root]; ok {
			f.readType(ref, member)
		}
	default:
		f.readChain(root, attrs, false)
	}
}

// noteCreated records `c = Container()` and `self.c = Container()`, where
// Container is an imported class, so members read on c count as members of
// Container. A callee counts as a class when its name starts with a capital
// letter, which keeps a factory function's result out.
func (f *pyFileUses) noteCreated(targets []parser2.Expr, value parser2.Expr) {
	call, ok := value.(*parser2.Call)
	if !ok || !pyLooksLikeClass(pyLastName(call.Func)) {
		return
	}
	ref, ok := f.typeRef(call.Func)
	if !ok {
		return
	}
	for _, t := range targets {
		switch t := t.(type) {
		case *parser2.Name:
			f.locals[t.Id] = ref
		case *parser2.Attribute:
			if root, ok := t.Value.(*parser2.Name); ok && root.Id == pySelf {
				f.selfAttrs[t.Attr] = ref
			}
		}
	}
}

func pyLooksLikeClass(name string) bool {
	return name != "" && 'A' <= name[0] && name[0] <= 'Z'
}

// noteSelfCopy records `self.rt = rt` where rt is a typed parameter.
func (f *pyFileUses) noteSelfCopy(targets []parser2.Expr, value parser2.Expr) {
	src, ok := value.(*parser2.Name)
	if !ok {
		return
	}
	ref, ok := f.locals[src.Id]
	if !ok {
		return
	}
	for _, t := range targets {
		if a, ok := t.(*parser2.Attribute); ok {
			if root, ok := a.Value.(*parser2.Name); ok && root.Id == pySelf {
				f.selfAttrs[a.Attr] = ref
			}
		}
	}
}

// typeRef finds the imported type an annotation names, through
// Optional[T], T | None and a string such as "Runtime".
func (f *pyFileUses) typeRef(annotation parser2.Expr) (pyTypeRef, bool) {
	switch a := annotation.(type) {
	case *parser2.Name:
		if b, ok := f.bindings[a.Id]; ok && b.key.name != "" {
			return pyTypeRef{key: b.key}, true
		}
	case *parser2.Attribute:
		if root, ok := a.Value.(*parser2.Name); ok {
			if b, ok := f.bindings[root.Id]; ok && b.modules == nil {
				return pyTypeRef{key: b.key, attr: a.Attr}, true
			}
		}
		return f.plainImportType(a)
	case *parser2.Subscript:
		if nameLooksLike(a.Value, "Optional") {
			return f.typeRef(a.Slice)
		}
	case *parser2.BinOp:
		if ref, ok := f.typeRef(a.Left); ok {
			return ref, true
		}
		return f.typeRef(a.Right)
	case *parser2.Constant:
		if s, ok := a.Value.(string); ok {
			if e := pyStringAnnotation(s); e != nil {
				return f.typeRef(e)
			}
		}
	}
	return pyTypeRef{}, false
}

// plainImportType finds the type a.b.Name names after `import a.b`, such as
// punq.Container after `import punq`.
func (f *pyFileUses) plainImportType(a *parser2.Attribute) (pyTypeRef, bool) {
	root, attrs := pyChain(a)
	b, ok := f.bindings[root]
	if !ok || b.modules == nil {
		return pyTypeRef{}, false
	}
	for _, m := range b.modules {
		parts := strings.Split(m, ".")[1:]
		if len(attrs) == len(parts)+1 && pyHasPrefix(attrs, parts) {
			return pyTypeRef{key: pyImportKey{module: m}, attr: attrs[len(parts)]}, true
		}
	}
	return pyTypeRef{}, false
}

// pyStringAnnotation turns a forward reference such as "Runtime" or
// "rt.Runtime" into the expression it names, or nil for anything else.
func pyStringAnnotation(s string) parser2.Expr {
	parts := strings.Split(strings.TrimSpace(s), ".")
	for _, p := range parts {
		if !isPythonIdentifier(p) {
			return nil
		}
	}
	var e parser2.Expr = &parser2.Name{Id: parts[0]}
	for _, p := range parts[1:] {
		e = &parser2.Attribute{Value: e, Attr: p}
	}
	return e
}

func isPythonIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || (i > 0 && '0' <= r && r <= '9') || r > 127 {
			continue
		}
		return false
	}
	return true
}

func (f *pyFileUses) exprs(list []parser2.Expr, typed bool) {
	for _, e := range list {
		f.expr(e, typed)
	}
}

// expr walks one expression. The flag typed marks an annotation, where every
// name is a type use.
func (f *pyFileUses) expr(e parser2.Expr, typed bool) {
	switch n := e.(type) {
	case nil:
	case *parser2.Name:
		f.readChain(n.Id, nil, typed)
	case *parser2.Attribute:
		root, attrs := pyChain(n)
		if root == "" {
			f.expr(pyChainBase(n), typed)
			return
		}
		f.readChain(root, attrs, typed)
	case *parser2.Constant:
		if s, ok := n.Value.(string); ok && typed {
			f.expr(pyStringAnnotation(s), true)
		}
	case *parser2.Call:
		f.expr(n.Func, false)
		f.exprs(n.Args, false)
		for _, kw := range n.Keywords {
			f.expr(kw.Value, false)
		}
	case *parser2.Subscript:
		switch {
		case typed:
			f.expr(n.Value, true)
			f.expr(n.Slice, true)
		case hasName(pyTypingGenerics, pyLastName(n.Value)):
			// Callable[[Injector], Db] outside an annotation, such as in a
			// type alias, is still a type expression.
			f.expr(n.Value, false)
			f.expr(n.Slice, true)
		case f.isDIMarker(n.Value):
			// Provide[Container.db] names a provider for the framework to
			// inject, so the container is read the way a type is.
			f.expr(n.Value, false)
			f.expr(n.Slice, true)
		default:
			f.subscript(n, pyGetItem)
		}
	default:
		for _, sub := range pySubExprs(e) {
			f.expr(sub, typed)
		}
	}
}

// readChain records a read of the attribute chain root.attrs on whatever root
// names: an import binding, a typed local, or a typed self attribute.
func (f *pyFileUses) readChain(root string, attrs []string, typed bool) {
	if b, ok := f.bindings[root]; ok {
		f.readBinding(b, attrs, typed)
		return
	}
	if root == pySelf && len(attrs) >= 2 {
		if ref, ok := f.selfAttrs[attrs[0]]; ok {
			f.readType(ref, attrs[1])
		}
		return
	}
	if ref, ok := f.locals[root]; ok && len(attrs) >= 1 {
		f.readType(ref, attrs[0])
	}
}

func (f *pyFileUses) readBinding(b *pyBinding, attrs []string, typed bool) {
	if b.modules != nil {
		f.readPlainImport(b, attrs, typed)
		return
	}
	u := f.use(b.key)
	mark(&u.self, typed)
	if len(attrs) == 0 {
		return
	}
	u.self.addMember(attrs[0])
	a := u.attr(attrs[0])
	mark(a, typed)
	if len(attrs) > 1 {
		a.addMember(attrs[1])
	}
}

// readPlainImport reads a.b.name.member after `import a.b`, choosing the
// longest module imported under a that the chain starts with.
func (f *pyFileUses) readPlainImport(b *pyBinding, attrs []string, typed bool) {
	modules := append([]string(nil), b.modules...)
	sort.Slice(modules, func(i, j int) bool { return len(modules[i]) > len(modules[j]) })
	for _, m := range modules {
		parts := strings.Split(m, ".")[1:]
		if len(attrs) <= len(parts) || !pyHasPrefix(attrs, parts) {
			continue
		}
		u := f.use(pyImportKey{module: m})
		a := u.attr(attrs[len(parts)])
		mark(a, typed)
		if len(attrs) > len(parts)+1 {
			a.addMember(attrs[len(parts)+1])
		}
		return
	}
}

func pyHasPrefix(attrs, prefix []string) bool {
	for i, p := range prefix {
		if attrs[i] != p {
			return false
		}
	}
	return true
}

// readType records a member read through a parameter, variable or self
// attribute declared with an imported type.
func (f *pyFileUses) readType(ref pyTypeRef, member string) {
	u := f.use(ref.key)
	if ref.attr == "" {
		u.self.addMember(member)
		return
	}
	u.attr(ref.attr).addMember(member)
}

// pyBuiltinType is Python's type, whose subscript type[Db] names a class.
const pyBuiltinType = "type"

// pyTypingGenerics are the generic types whose subscript is a type
// expression wherever it appears, such as Callable[[Injector], Db] in a
// module-level type alias.
var pyTypingGenerics = map[string]struct{}{
	"Callable": {}, "Optional": {}, "Union": {}, "Type": {}, pyBuiltinType: {}, "Annotated": {},
	"ClassVar": {}, "Final": {}, "List": {}, "list": {}, "Dict": {}, "dict": {},
	"Tuple": {}, "tuple": {}, "Set": {}, "set": {}, "FrozenSet": {}, "frozenset": {},
	"Sequence": {}, "Mapping": {}, "Iterable": {}, "Iterator": {}, "Awaitable": {},
}

// isDIMarker reports a dependency-injector marker such as Provide, or
// wiring.Provide, imported from dependency_injector.
func (f *pyFileUses) isDIMarker(e parser2.Expr) bool {
	name := pyLastName(e)
	if !hasName(pyDIMarkers, name) {
		return false
	}
	var root string
	switch v := e.(type) {
	case *parser2.Name:
		root = v.Id
	case *parser2.Attribute:
		root, _ = pyChain(v)
	}
	b, ok := f.bindings[root]
	if !ok {
		return false
	}
	module := b.key.module
	if b.modules != nil {
		module = b.modules[0]
	}
	return strings.HasPrefix(module, FrameworkDependencyInjector)
}

func mark(u *pyEntityUse, typed bool) {
	if typed {
		u.typed = true
	} else {
		u.value = true
	}
}

// pyChain splits a.b.c into a and [b c]. It returns an empty root when the
// chain doesn't start at a name, such as f().b.
func pyChain(a *parser2.Attribute) (string, []string) {
	var attrs []string
	var e parser2.Expr = a
	for {
		switch n := e.(type) {
		case *parser2.Attribute:
			attrs = append([]string{n.Attr}, attrs...)
			e = n.Value
		case *parser2.Name:
			return n.Id, attrs
		default:
			return "", nil
		}
	}
}

// pyChainBase returns the expression an attribute chain starts from.
func pyChainBase(a *parser2.Attribute) parser2.Expr {
	var e parser2.Expr = a
	for {
		n, ok := e.(*parser2.Attribute)
		if !ok {
			return e
		}
		e = n.Value
	}
}

// pySubExprs returns the direct sub-expressions of the expressions expr
// doesn't handle itself.
func pySubExprs(e parser2.Expr) []parser2.Expr {
	switch n := e.(type) {
	case *parser2.BoolOp:
		return n.Values
	case *parser2.BinOp:
		return []parser2.Expr{n.Left, n.Right}
	case *parser2.UnaryOp:
		return []parser2.Expr{n.Operand}
	case *parser2.Compare:
		return append([]parser2.Expr{n.Left}, n.Comparators...)
	case *parser2.IfExp:
		return []parser2.Expr{n.Test, n.Body, n.OrElse}
	case *parser2.List:
		return n.Elts
	case *parser2.Tuple:
		return n.Elts
	case *parser2.Set:
		return n.Elts
	case *parser2.Dict:
		return append(append([]parser2.Expr(nil), n.Keys...), n.Values...)
	case *parser2.Starred:
		return []parser2.Expr{n.Value}
	case *parser2.Await:
		return []parser2.Expr{n.Value}
	case *parser2.Yield:
		return []parser2.Expr{n.Value}
	case *parser2.YieldFrom:
		return []parser2.Expr{n.Value}
	case *parser2.NamedExpr:
		return []parser2.Expr{n.Value}
	case *parser2.Lambda:
		return []parser2.Expr{n.Body}
	case *parser2.JoinedStr:
		return n.Values
	case *parser2.FormattedValue:
		return []parser2.Expr{n.Value}
	case *parser2.Slice:
		return []parser2.Expr{n.Lower, n.Upper, n.Step}
	case *parser2.ListComp:
		return pyCompExprs(n.Gens, n.Elt)
	case *parser2.SetComp:
		return pyCompExprs(n.Gens, n.Elt)
	case *parser2.GeneratorExp:
		return pyCompExprs(n.Gens, n.Elt)
	case *parser2.DictComp:
		return pyCompExprs(n.Gens, n.Key, n.Value)
	}
	return nil
}

func pyCompExprs(gens []*parser2.Comprehension, elts ...parser2.Expr) []parser2.Expr {
	out := append([]parser2.Expr(nil), elts...)
	for _, g := range gens {
		out = append(out, g.Iter)
		out = append(out, g.Ifs...)
	}
	return out
}

// pythonImportUses turns each package's raw uses into an ImportUse per
// first-party package it imports, keyed by package path. Every edge in graph
// gets a record, empty when the importer uses no name it can see. The map
// modules holds each package's module files by stem, so `from shop import wiring`
// reads wiring as a module of shop.
func pythonImportUses(
	index Index,
	graph map[string][]string,
	raw map[string]map[pyImportKey]*pyRawUse,
	names pythonNameScopes,
	modules map[string]map[string]struct{},
) map[string]map[string]ImportUse {
	out := map[string]map[string]ImportUse{}
	for path, targets := range graph {
		merged := map[string]*specUse{}
		for key, u := range raw[path] {
			target, namespace, ok := names.resolveUse(path, index.Packages[path].Name, key, modules)
			if !ok || target == path {
				continue
			}
			su := merged[target]
			if su == nil {
				su = newSpecUse()
				merged[target] = su
			}
			if !namespace {
				addPyEntity(su, key.name, &u.self, u.typeOnly)
				continue
			}
			for attr, e := range u.attrs {
				addPyEntity(su, attr, e, u.typeOnly)
			}
		}
		byTarget := make(map[string]ImportUse, len(targets))
		for _, target := range targets {
			byTarget[target] = merged[target].importUse()
		}
		out[path] = byTarget
	}
	return out
}

// addPyEntity adds one imported name and how the package uses it. Every
// name imported under if TYPE_CHECKING: is a type use.
func addPyEntity(su *specUse, name string, e *pyEntityUse, typeOnly bool) {
	su.names[name] = struct{}{}
	switch {
	case typeOnly:
		su.types[name] = struct{}{}
	default:
		if e.value {
			su.values[name] = struct{}{}
		}
		if e.typed {
			su.types[name] = struct{}{}
		}
	}
	for m := range e.members {
		su.addField(name, m)
	}
}

// resolveUse finds the package an import made in package pkg at path lands on, and
// whether the binding names a module, whose attributes are the names used,
// or an entity of the package. A from import names a module when it names
// a subpackage or a module file of the package.
func (s pythonNameScopes) resolveUse(path, pkg string, key pyImportKey, modules map[string]map[string]struct{}) (string, bool, bool) {
	abs, ok := absolutePythonImport(pkg, pythonImport{Module: key.module, Level: key.level})
	if !ok || abs.Module == "" {
		return "", false, false
	}
	n := s.forImport(path, abs.Module)
	if key.name != "" {
		if target, ok := n.lookup(abs.Module + "." + key.name); ok {
			return target, true, true
		}
	}
	target, ok := n.longestPrefix(abs.Module)
	if !ok {
		return "", false, false
	}
	if key.name == "" {
		return target, true, true
	}
	if exact, ok := n.lookup(abs.Module); ok && exact == target {
		if _, isModule := modules[target][key.name]; isModule {
			return target, true, true
		}
	}
	return target, false, true
}
