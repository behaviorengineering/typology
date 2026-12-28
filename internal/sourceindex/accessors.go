package sourceindex

import (
	"sort"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// errorTypeName is Go's built-in error type.
const errorTypeName = "error"

// accessorShapes finds the global accessors of one package: exported
// functions whose body returns a package-level variable, such as
// func Default() *Runtime { return std }, and generic exported getters that
// read one, such as func Get[T any]() T, which looks a value up in a
// package-level container.
type accessorShapes struct {
	pkgVars    map[string]struct{}
	topLevel   map[meaning.Node]struct{}
	candidates []*meaning.Func
}

func newAccessorShapes() *accessorShapes {
	return &accessorShapes{pkgVars: map[string]struct{}{}, topLevel: map[meaning.Node]struct{}{}}
}

func (a *accessorShapes) add(f *meaning.File) {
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

// result returns the exported functions that return a package-level
// variable, sorted. It runs after every file is added, because the variable
// may be declared in another file.
func (a *accessorShapes) result() []string {
	var names []string
	for _, fn := range a.candidates {
		if a.returnsPackageVar(fn) || a.isGenericGetter(fn) {
			names = append(names, fn.Name)
		}
	}
	sort.Strings(names)
	return names
}

// returnsPackageVar reports a function whose first result that isn't an
// error is, in some return statement, a package-level variable or a field
// or a method call with no arguments on one. Returns inside function
// literals don't count.
func (a *accessorShapes) returnsPackageVar(fn *meaning.Func) bool {
	at, total := firstValueResult(fn.Results)
	if at < 0 {
		return false
	}
	found := false
	meaning.Walk(fn.Body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Lambda:
			return false
		case *meaning.Return:
			if len(v.Values) == total && a.isPackageVar(rootName(v.Values[at])) {
				found = true
			}
		}
		return !found
	})
	return found
}

// isGenericGetter reports a generic function with a result that isn't an
// error and a body that reads a package-level variable, such as a Get[T]
// that asks a package-level container for a T.
func (a *accessorShapes) isGenericGetter(fn *meaning.Func) bool {
	if at, _ := firstValueResult(fn.Results); at < 0 || len(fn.TypeParams) == 0 {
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

// mentionsPackageVar also takes a member's own name for a variable's.
func (a *accessorShapes) mentionsPackageVar(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Name:
		return a.isPackageVar(v)
	case *meaning.Member:
		_, ok := a.pkgVars[v.Name]
		return ok
	}
	return false
}

// isPackageVar reports a name that names a package-level variable and
// that no local declaration shadows.
func (a *accessorShapes) isPackageVar(name *meaning.Name) bool {
	if name == nil {
		return false
	}
	if _, ok := a.pkgVars[name.Text]; !ok {
		return false
	}
	_, ok := a.topLevel[name.Decl]
	return ok || name.Decl == nil
}

// firstValueResult returns the position of the first result that isn't an
// error, and the number of results.
func firstValueResult(results []*meaning.Param) (at, total int) {
	at = -1
	for _, r := range results {
		if at < 0 && !treeIsErrorType(r.Type) {
			at = total
		}
		total += max(len(r.Names), 1)
	}
	return at, total
}

// rootName returns the variable an expression reads, through &v, *v, v.f
// and a method call with no arguments such as v.Load() or v.Get(), or nil
// for any other expression.
func rootName(n meaning.Node) *meaning.Name {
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
