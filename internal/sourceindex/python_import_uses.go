package sourceindex

import (
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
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
func collectPythonImportUses(body []meaning.Node, uses map[pyImportKey]*pyRawUse) {
	f := &pyFileUses{
		uses:      uses,
		bindings:  map[string]*pyBinding{},
		locals:    map[string]pyTypeRef{},
		selfAttrs: map[string]pyTypeRef{},
	}
	f.bindStmts(body, false)
	if len(f.bindings) == 0 {
		return
	}
	for _, b := range f.bindings {
		if b.key.name != "" {
			f.use(b.key).typeOnly = f.use(b.key).typeOnly || b.typeOnly
		}
	}
	f.stmts(body)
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
func (f *pyFileUses) bindStmts(stmts []meaning.Node, typeOnly bool) {
	for _, st := range stmts {
		switch n := st.(type) {
		case *meaning.Import:
			if len(n.Members) == 0 {
				f.bindImport(n, typeOnly)
			}
			for _, m := range n.Members {
				if m.Name != "*" {
					f.bindings[m.Local] = &pyBinding{key: pyImportKey{module: n.Path, level: n.Level, name: m.Name}, typeOnly: typeOnly}
				}
			}
		case *meaning.Switch:
			for _, c := range n.Cases {
				f.bindStmts(c.Body, typeOnly || nameLooksLike(pyIfTest(n, c), pyTypeChecking))
			}
		case *meaning.Func:
			f.bindStmts(n.Body.Inner, typeOnly)
		case *meaning.TypeDef:
			if n.Body != nil {
				f.bindStmts(n.Body.Inner, typeOnly)
			}
		default:
			for _, body := range pyStatementBodies(st) {
				f.bindStmts(body, typeOnly)
			}
		}
	}
}

// bindImport records `import a.b` under a, or `import a.b as m` under m.
func (f *pyFileUses) bindImport(n *meaning.Import, typeOnly bool) {
	key := pyImportKey{module: n.Path}
	if n.Alias {
		f.bindings[n.Name] = &pyBinding{key: key, typeOnly: typeOnly}
		f.use(key).typeOnly = f.use(key).typeOnly || typeOnly
		return
	}
	b := f.bindings[n.Name]
	if b == nil || b.modules == nil {
		b = &pyBinding{typeOnly: typeOnly}
		f.bindings[n.Name] = b
	}
	b.modules = append(b.modules, n.Path)
	f.use(key).typeOnly = f.use(key).typeOnly || typeOnly
}

func (f *pyFileUses) stmts(stmts []meaning.Node) {
	for _, st := range stmts {
		f.stmt(st)
	}
}

func (f *pyFileUses) stmt(st meaning.Node) {
	switch n := st.(type) {
	case *meaning.Import:
	case *meaning.Func:
		f.funcDef(n)
	case *meaning.TypeDef:
		if n.Body != nil {
			f.exprs(n.Decorators, false)
			f.args(n.Bases)
			f.stmts(n.Body.Inner)
		}
	case *meaning.Assign:
		f.assign(n)
	case *meaning.Switch:
		f.expr(n.On, false)
		for _, c := range n.Cases {
			f.expr(pyIfTest(n, c), false)
			f.stmts(c.Body)
		}
	case *meaning.Group:
		f.group(n)
	default:
		f.expr(st, false)
	}
}

func (f *pyFileUses) assign(n *meaning.Assign) {
	value := pyOnly(n.Values)
	if n.Type != nil {
		f.expr(n.Type, true)
		f.expr(value, false)
		f.noteCreated(n.Targets, value)
		for _, t := range n.Targets {
			f.noteAnnotated(t, n.Type)
		}
		return
	}
	f.expr(value, false)
	f.targets(n.Targets)
	f.noteSelfCopy(n.Targets, value)
	f.noteCreated(n.Targets, value)
}

// group walks a statement without a shape of its own, such as a loop: what it
// starts with, then the statements inside.
func (f *pyFileUses) group(g *meaning.Group) {
	bodies := pyStatementBodies(g)
	for _, part := range g.Inner {
		switch p := part.(type) {
		case *meaning.Case:
			f.exprs(p.Values, false)
			continue
		case *meaning.Group:
			if p.Block {
				continue
			}
		case *meaning.Assign:
			if p.Each && len(bodies) > 0 {
				// A loop's own variable. One in a comprehension is not a read.
				f.exprs(p.Targets, false)
			}
		}
		f.expr(part, false)
	}
	for _, body := range bodies {
		f.stmts(body)
	}
}

func (f *pyFileUses) funcDef(fn *meaning.Func) {
	f.exprs(fn.Decorators, false)
	for _, p := range fn.Params {
		f.expr(p.Type, true)
		if ref, ok := f.typeRef(p.Type); ok {
			for _, name := range p.Names {
				f.locals[name] = ref
			}
		}
	}
	for _, p := range fn.Params {
		f.expr(p.Default, false)
	}
	for _, r := range fn.Results {
		f.expr(r.Type, true)
	}
	f.stmts(fn.Body.Inner)
}

// noteAnnotated records `x: Runtime = ...` and `self.rt: Runtime = ...`. A
// bare name in a class body, such as `rt: Runtime`, is a field read later
// as self.rt, so it goes in both maps.
func (f *pyFileUses) noteAnnotated(target, annotation meaning.Node) {
	ref, ok := f.typeRef(annotation)
	if !ok {
		return
	}
	switch t := target.(type) {
	case *meaning.Name:
		f.locals[t.Text] = ref
		f.selfAttrs[t.Text] = ref
	case *meaning.Member:
		if root, ok := t.Of.(*meaning.Name); ok && root.Text == pySelf {
			f.selfAttrs[t.Name] = ref
		}
	}
}

// targets walks the targets of an assignment. A subscript target such as
// container[Db] = db reads __setitem__ on what it indexes.
func (f *pyFileUses) targets(targets []meaning.Node) {
	for _, t := range targets {
		sub, ok := t.(*meaning.Index)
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
func (f *pyFileUses) subscript(n *meaning.Index, member string) {
	switch v := n.Of.(type) {
	case *meaning.Name:
		f.readInstance(v.Text, nil, member)
	case *meaning.Member:
		if root, attrs := pyChain(v); root != "" {
			f.readInstance(root, attrs, member)
		} else {
			f.expr(v, false)
		}
	default:
		f.expr(n.Of, false)
	}
	f.exprs(n.At, false)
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
func (f *pyFileUses) noteCreated(targets []meaning.Node, value meaning.Node) {
	call, ok := value.(*meaning.Call)
	if !ok || !pyLooksLikeClass(pyLastName(call.Callee)) {
		return
	}
	ref, ok := f.typeRef(call.Callee)
	if !ok {
		return
	}
	for _, t := range targets {
		switch t := t.(type) {
		case *meaning.Name:
			f.locals[t.Text] = ref
		case *meaning.Member:
			if root, ok := t.Of.(*meaning.Name); ok && root.Text == pySelf {
				f.selfAttrs[t.Name] = ref
			}
		}
	}
}

func pyLooksLikeClass(name string) bool {
	return name != "" && 'A' <= name[0] && name[0] <= 'Z'
}

// noteSelfCopy records `self.rt = rt` where rt is a typed parameter.
func (f *pyFileUses) noteSelfCopy(targets []meaning.Node, value meaning.Node) {
	src, ok := value.(*meaning.Name)
	if !ok {
		return
	}
	ref, ok := f.locals[src.Text]
	if !ok {
		return
	}
	for _, t := range targets {
		if a, ok := t.(*meaning.Member); ok {
			if root, ok := a.Of.(*meaning.Name); ok && root.Text == pySelf {
				f.selfAttrs[a.Name] = ref
			}
		}
	}
}

// typeRef finds the imported type an annotation names, through
// Optional[T], T | None and a string such as "Runtime".
func (f *pyFileUses) typeRef(annotation meaning.Node) (pyTypeRef, bool) {
	switch a := annotation.(type) {
	case *meaning.Name:
		if b, ok := f.bindings[a.Text]; ok && b.key.name != "" {
			return pyTypeRef{key: b.key}, true
		}
	case *meaning.Member:
		if root, ok := a.Of.(*meaning.Name); ok {
			if b, ok := f.bindings[root.Text]; ok && b.modules == nil {
				return pyTypeRef{key: b.key, attr: a.Name}, true
			}
		}
		return f.plainImportType(a)
	case *meaning.Index:
		if nameLooksLike(a.Of, "Optional") {
			return f.typeRef(pyOnly(a.At))
		}
	case *meaning.Operation:
		if a.Op != pyUnion {
			break
		}
		for _, side := range a.Operands {
			if ref, ok := f.typeRef(side); ok {
				return ref, true
			}
		}
	case *meaning.Literal:
		if a.Kind == meaning.LiteralString {
			if e := pyStringAnnotation(a.Value); e != nil {
				return f.typeRef(e)
			}
		}
	}
	return pyTypeRef{}, false
}

// plainImportType finds the type a.b.Name names after `import a.b`, such as
// punq.Container after `import punq`.
func (f *pyFileUses) plainImportType(a *meaning.Member) (pyTypeRef, bool) {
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
func pyStringAnnotation(s string) meaning.Node {
	parts := strings.Split(strings.TrimSpace(s), ".")
	for _, p := range parts {
		if !isPythonIdentifier(p) {
			return nil
		}
	}
	var e meaning.Node = &meaning.Name{Text: parts[0]}
	for _, p := range parts[1:] {
		e = &meaning.Member{Of: e, Name: p}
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

func (f *pyFileUses) exprs(list []meaning.Node, typed bool) {
	for _, e := range list {
		f.expr(e, typed)
	}
}

// args walks the arguments of a call or a class. The name one is passed by is
// no use of anything here.
func (f *pyFileUses) args(list []meaning.Node) {
	for _, a := range list {
		if named, ok := a.(*meaning.Pair); ok {
			a = named.Value
		}
		f.expr(a, false)
	}
}

// expr walks one expression. The flag typed marks an annotation, where every
// name is a type use.
func (f *pyFileUses) expr(e meaning.Node, typed bool) {
	switch n := e.(type) {
	case nil:
	case *meaning.Name:
		f.readChain(n.Text, nil, typed)
	case *meaning.Member:
		root, attrs := pyChain(n)
		if root == "" {
			f.expr(pyChainBase(n), typed)
			return
		}
		f.readChain(root, attrs, typed)
	case *meaning.Literal:
		if n.Kind == meaning.LiteralString && typed {
			f.expr(pyStringAnnotation(n.Value), true)
		}
	case *meaning.Call:
		f.expr(n.Callee, false)
		f.args(n.Args)
	case *meaning.Index:
		switch {
		case typed:
			f.expr(n.Of, true)
			f.exprs(n.At, true)
		case hasName(pyTypingGenerics, pyLastName(n.Of)):
			// Callable[[Injector], Db] outside an annotation, such as in a
			// type alias, is still a type expression.
			f.expr(n.Of, false)
			f.exprs(n.At, true)
		case f.isDIMarker(n.Of):
			// Provide[Container.db] names a provider for the framework to
			// inject, so the container is read the way a type is.
			f.expr(n.Of, false)
			f.exprs(n.At, true)
		default:
			f.subscript(n, pyGetItem)
		}
	case *meaning.Assign:
		// Inside an expression, the target is a new name and not a read.
		f.exprs(n.Values, typed)
	case *meaning.Lambda:
		f.expr(n.Body, typed)
	default:
		f.exprs(e.Parts(), typed)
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
func (f *pyFileUses) isDIMarker(e meaning.Node) bool {
	name := pyLastName(e)
	if !hasName(pyDIMarkers, name) {
		return false
	}
	var root string
	switch v := e.(type) {
	case *meaning.Name:
		root = v.Text
	case *meaning.Member:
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
func pyChain(a *meaning.Member) (string, []string) {
	var attrs []string
	var e meaning.Node = a
	for {
		switch n := e.(type) {
		case *meaning.Member:
			attrs = append([]string{n.Name}, attrs...)
			e = n.Of
		case *meaning.Name:
			return n.Text, attrs
		default:
			return "", nil
		}
	}
}

// pyChainBase returns the expression an attribute chain starts from.
func pyChainBase(a *meaning.Member) meaning.Node {
	var e meaning.Node = a
	for {
		n, ok := e.(*meaning.Member)
		if !ok {
			return e
		}
		e = n.Of
	}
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
