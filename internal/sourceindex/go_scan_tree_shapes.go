package sourceindex

import (
	"sort"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// treeAccessors is accessorShapes over the shared tree.
type treeAccessors struct {
	pkgVars    map[string]struct{}
	topLevel   map[meaning.Node]struct{}
	candidates []*meaning.Func
}

func newTreeAccessors() *treeAccessors {
	return &treeAccessors{pkgVars: map[string]struct{}{}, topLevel: map[meaning.Node]struct{}{}}
}

func (a *treeAccessors) add(f *meaning.File) {
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.ValueDef:
			if d.Constant {
				continue
			}
			a.topLevel[d] = struct{}{}
			for _, name := range d.Names {
				a.pkgVars[name] = struct{}{}
			}
		case *meaning.Func:
			if d.Receiver == nil && d.Body != nil && isExportedGoName(d.Name) && len(d.Results) > 0 {
				a.candidates = append(a.candidates, d)
			}
		}
	}
}

func (a *treeAccessors) result() []string {
	var names []string
	for _, fn := range a.candidates {
		if a.returnsPackageVar(fn) || a.isGenericGetter(fn) {
			names = append(names, fn.Name)
		}
	}
	sort.Strings(names)
	return names
}

func (a *treeAccessors) returnsPackageVar(fn *meaning.Func) bool {
	at, total := treeFirstValueResult(fn.Results)
	if at < 0 {
		return false
	}
	found := false
	meaning.Walk(fn.Body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Lambda:
			return false
		case *meaning.Return:
			if len(v.Values) == total && a.isPackageVar(treeRootName(v.Values[at])) {
				found = true
			}
		}
		return !found
	})
	return found
}

func (a *treeAccessors) isGenericGetter(fn *meaning.Func) bool {
	if at, _ := treeFirstValueResult(fn.Results); at < 0 || len(fn.TypeParams) == 0 {
		return false
	}
	found := false
	meaning.Walk(fn.Body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Member:
			// v.Name names a field or method, never a package-level variable.
			meaning.Walk(v.Of, func(m meaning.Node) bool {
				found = found || a.mentionsPackageVar(m)
				return !found
			})
			return false
		case *meaning.Name:
			found = found || a.isPackageVar(v)
		}
		return !found
	})
	return found
}

// mentionsPackageVar also takes a member's own name for a variable's, as the
// go/ast rule does.
func (a *treeAccessors) mentionsPackageVar(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Name:
		return a.isPackageVar(v)
	case *meaning.Member:
		_, ok := a.pkgVars[v.Name]
		return ok
	}
	return false
}

func (a *treeAccessors) isPackageVar(name *meaning.Name) bool {
	if name == nil {
		return false
	}
	if _, ok := a.pkgVars[name.Text]; !ok {
		return false
	}
	_, ok := a.topLevel[name.Decl]
	return ok || name.Decl == nil
}

func treeFirstValueResult(results []*meaning.Param) (at, total int) {
	at = -1
	for _, r := range results {
		if at < 0 && !treeIsErrorType(r.Type) {
			at = total
		}
		total += max(len(r.Names), 1)
	}
	return at, total
}

// treeRootName is rootIdent over the shared tree.
func treeRootName(n meaning.Node) *meaning.Name {
	for {
		switch v := n.(type) {
		case *meaning.Name:
			return v
		case *meaning.Pointer:
			n = v.Of
		case *meaning.Member:
			n = v.Of
		case *meaning.Call:
			m, ok := v.Callee.(*meaning.Member)
			if !ok || len(v.Args) != 0 || len(v.TypeArgs) != 0 {
				return nil
			}
			n = m.Of
		default:
			return nil
		}
	}
}

// treeContainers fills containerShapes from the shared tree.
type treeContainers struct{ containerShapes }

func (c *treeContainers) add(f *meaning.File) {
	aliases := map[string]string{} // local name -> import path
	for _, imp := range f.Imports {
		aliases[treeImportName(imp)] = imp.Path
	}
	topLevel := map[meaning.Node]struct{}{}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.ValueDef:
			topLevel[d] = struct{}{}
			for _, name := range d.Names {
				c.pkgVars[name] = struct{}{}
			}
			for _, v := range d.Values {
				if treeIsContainerCall(v, aliases) {
					c.holdsFramework = true
				}
			}
		case *meaning.TypeDef:
			c.noteServiceBag(d, aliases)
		}
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*meaning.Func); ok && fn.Body == nil {
			continue
		}
		c.noteStores(decl, aliases, topLevel)
	}
}

func (c *treeContainers) noteStores(decl meaning.Node, aliases map[string]string, topLevel map[meaning.Node]struct{}) {
	locals := map[string]struct{}{}
	fresh := func(n meaning.Node) bool {
		if name, ok := n.(*meaning.Name); ok {
			_, held := locals[name.Text]
			return held
		}
		return treeIsContainerCall(n, aliases)
	}
	meaning.Walk(decl, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Assign:
			c.noteAssign(v, fresh, locals, topLevel)
		case *meaning.ValueDef:
			if _, ok := topLevel[v]; ok {
				return true
			}
			for i, value := range v.Values {
				if i < len(v.Names) && fresh(value) {
					locals[v.Names[i]] = struct{}{}
				}
			}
		case *meaning.Pair:
			if fresh(v.Value) {
				c.holdsFramework = true
			}
		}
		return true
	})
}

func (c *treeContainers) noteAssign(a *meaning.Assign, fresh func(meaning.Node) bool, locals map[string]struct{}, topLevel map[meaning.Node]struct{}) {
	if a.Each || len(a.Targets) != len(a.Values) {
		return
	}
	for i, value := range a.Values {
		if !fresh(value) {
			continue
		}
		switch target := a.Targets[i].(type) {
		case *meaning.Member:
			c.holdsFramework = true
		case *meaning.Name:
			if target.Text == "_" {
				continue
			}
			_, pkgLevel := topLevel[target.Decl]
			if a.Declares || target.Decl != nil && !pkgLevel {
				locals[target.Text] = struct{}{}
				continue
			}
			c.assignedVars[target.Text] = struct{}{}
		}
	}
}

func (c *treeContainers) noteServiceBag(d *meaning.TypeDef, aliases map[string]string) {
	st, ok := d.Type.(*meaning.Type)
	if !ok || st.Form != meaning.FormRecord || !isExportedGoName(d.Name) || !isContainerTypeName(d.Name) {
		return
	}
	pkgs := c.bagPackages[d.Name]
	if pkgs == nil {
		pkgs = map[string]struct{}{}
		c.bagPackages[d.Name] = pkgs
	}
	for _, part := range st.Inner {
		field, ok := part.(*meaning.Field)
		if !ok {
			continue
		}
		meaning.Walk(field.Type, func(n meaning.Node) bool {
			if base, _, ok := treeSelector(n); ok {
				if name, ok := base.(*meaning.Name); ok {
					if path, ok := aliases[name.Text]; ok {
						pkgs[path] = struct{}{}
					}
				}
			}
			return true
		})
	}
}

func treeIsContainerCall(n meaning.Node, aliases map[string]string) bool {
	call, ok := n.(*meaning.Call)
	if !ok || len(call.TypeArgs) > 0 {
		return false
	}
	m, ok := call.Callee.(*meaning.Member)
	if !ok {
		return false
	}
	base, ok := m.Of.(*meaning.Name)
	return ok && isContainerConstructor(aliases[base.Text], m.Name)
}

// treeTelemetry is telemetryShapes over the shared tree.
type treeTelemetry struct {
	pkgValues   map[string]treeExpr
	handlers    []treeExpr
	wrapsOTel   bool
	passThrough bool
}

// treeExpr is an expression with the import names of the file it is in.
type treeExpr struct {
	expr    meaning.Node
	imports map[string]string
}

func newTreeTelemetry() *treeTelemetry {
	return &treeTelemetry{pkgValues: map[string]treeExpr{}, passThrough: true}
}

func (s *treeTelemetry) add(f *meaning.File) {
	imports := map[string]string{}
	for _, imp := range f.Imports {
		if name := treeImportName(imp); name != "_" && name != "." {
			imports[name] = imp.Path
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.ValueDef:
			if d.Constant || len(d.Values) != len(d.Names) {
				break
			}
			for i, name := range d.Names {
				s.pkgValues[name] = treeExpr{d.Values[i], imports}
			}
		case *meaning.Func:
			s.noteServeHTTP(d)
		}
		meaning.Walk(decl, func(n meaning.Node) bool {
			if call, ok := n.(*meaning.Call); ok && len(call.TypeArgs) == 0 {
				s.noteCall(call, imports)
			}
			return true
		})
	}
}

func (s *treeTelemetry) noteCall(call *meaning.Call, imports map[string]string) {
	m, ok := call.Callee.(*meaning.Member)
	if !ok {
		return
	}
	if _, ok := routeMethods[m.Name]; ok && len(call.Args) >= 2 {
		s.handlers = append(s.handlers, treeExpr{call.Args[1], imports})
	}
	if _, ok := otelWrapConstructors[m.Name]; ok && treeImportedPackage(m.Of, imports) == otelHTTPImport {
		s.wrapsOTel = true
	}
}

func (s *treeTelemetry) noteServeHTTP(fn *meaning.Func) {
	if fn.Receiver == nil || fn.Name != methodServeHTTP || fn.Body == nil {
		return
	}
	delegates := false
	if names := fn.Receiver.Names; len(names) > 0 {
		meaning.Walk(fn.Body, func(n meaning.Node) bool {
			delegates = delegates || treeServesField(n, names[0])
			return !delegates
		})
	}
	if !delegates {
		s.passThrough = false
	}
}

// treeServesField reports a call such as recv.next.ServeHTTP(w, r).
func treeServesField(n meaning.Node, recv string) bool {
	call, ok := n.(*meaning.Call)
	if !ok || len(call.TypeArgs) > 0 {
		return false
	}
	m, ok := call.Callee.(*meaning.Member)
	if !ok || m.Name != methodServeHTTP {
		return false
	}
	field, ok := m.Of.(*meaning.Member)
	if !ok {
		return false
	}
	base, ok := field.Of.(*meaning.Name)
	return ok && base.Text == recv
}

func (s *treeTelemetry) result() (servesOnly, wrapsOnly bool) {
	allTelemetry := true
	for _, h := range s.handlers {
		allTelemetry = allTelemetry && s.isTelemetryHandler(h, 0)
	}
	return allTelemetry && len(s.handlers) > 0, allTelemetry && s.wrapsOTel && s.passThrough
}

func (s *treeTelemetry) isTelemetryHandler(h treeExpr, hops int) bool {
	if hops > maxHandlerHops {
		return false
	}
	switch e := h.expr.(type) {
	case *meaning.Member:
		return isTelemetryImport(treeImportedPackage(e.Of, h.imports)) ||
			e.Name == methodServeHTTP && s.isTelemetryHandler(treeExpr{e.Of, h.imports}, hops)
	case *meaning.Call:
		m, ok := e.Callee.(*meaning.Member)
		if !ok || len(e.TypeArgs) > 0 {
			return false
		}
		if isTelemetryImport(treeImportedPackage(m.Of, h.imports)) {
			return true
		}
		_, wraps := handlerWrappers[m.Name]
		return wraps && len(e.Args) == 1 && s.isTelemetryHandler(treeExpr{e.Args[0], h.imports}, hops)
	case *meaning.Name:
		values := s.nameValues(e, h.imports, hops)
		for _, v := range values {
			if !s.isTelemetryHandler(v, hops+1) {
				return false
			}
		}
		return len(values) > 0
	}
	return false
}

// nameValues returns the expressions a variable can hold, or nil when they are
// not known.
func (s *treeTelemetry) nameValues(name *meaning.Name, imports map[string]string, hops int) []treeExpr {
	switch d := name.Decl.(type) {
	case nil:
		if v, ok := s.pkgValues[name.Text]; ok {
			return []treeExpr{v}
		}
	case *meaning.Assign:
		for i, target := range d.Targets {
			if t, ok := target.(*meaning.Name); !ok || t.Text != name.Text || t.Decl != name.Decl {
				continue
			}
			switch {
			case d.Each && i > 0:
				return s.collectionValues(treeExpr{d.Values[0], imports}, hops)
			case !d.Each && len(d.Values) == len(d.Targets):
				return []treeExpr{{d.Values[i], imports}}
			}
			return nil
		}
	case *meaning.ValueDef:
		for i, declared := range d.Names {
			if declared == name.Text && i < len(d.Values) {
				return []treeExpr{{d.Values[i], imports}}
			}
		}
	}
	return nil
}

func (s *treeTelemetry) collectionValues(ref treeExpr, hops int) []treeExpr {
	if hops > maxHandlerHops {
		return nil
	}
	switch v := ref.expr.(type) {
	case *meaning.Name:
		if values := s.nameValues(v, ref.imports, hops+1); len(values) == 1 {
			return s.collectionValues(values[0], hops+1)
		}
	case *meaning.Collection:
		out := make([]treeExpr, 0, len(v.Items))
		for _, item := range v.Items {
			if pair, ok := item.(*meaning.Pair); ok {
				item = pair.Value
			}
			out = append(out, treeExpr{item, ref.imports})
		}
		return out
	}
	return nil
}

// treeImportedPackage returns the import path a name stands for, or "" when a
// local or package variable shadows it.
func treeImportedPackage(n meaning.Node, imports map[string]string) string {
	if name, ok := n.(*meaning.Name); ok && name.Decl == nil {
		return imports[name.Text]
	}
	return ""
}
