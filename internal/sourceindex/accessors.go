package sourceindex

import (
	"go/ast"
	"go/token"
	"sort"
)

// accessorLoad is the method of sync/atomic values, such as atomic.Pointer,
// that a global accessor calls to read its package-level variable.
const accessorLoad = "Load"

// errorTypeName is Go's built-in error type.
const errorTypeName = "error"

// accessorShapes finds the global accessors of one package: exported
// functions whose body returns a package-level variable, such as
// func Default() *Runtime { return std }.
type accessorShapes struct {
	pkgVars    map[string]struct{}
	topLevel   map[any]struct{}
	candidates []*ast.FuncDecl
}

func newAccessorShapes() *accessorShapes {
	return &accessorShapes{pkgVars: map[string]struct{}{}, topLevel: map[any]struct{}{}}
}

func (a *accessorShapes) add(f *ast.File) {
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				a.topLevel[vs] = struct{}{}
				for _, name := range vs.Names {
					a.pkgVars[name.Name] = struct{}{}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil && d.Body != nil && ast.IsExported(d.Name.Name) && d.Type.Results != nil {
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
	for _, fd := range a.candidates {
		if a.returnsPackageVar(fd) {
			names = append(names, fd.Name.Name)
		}
	}
	sort.Strings(names)
	return names
}

// returnsPackageVar reports a function whose first result that isn't an
// error is, in some return statement, a package-level variable or a field
// or atomic Load of one. Returns inside function literals don't count.
func (a *accessorShapes) returnsPackageVar(fd *ast.FuncDecl) bool {
	at, total := firstValueResult(fd.Type.Results)
	if at < 0 {
		return false
	}
	found := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(x.Results) == total && a.isPackageVar(rootIdent(x.Results[at])) {
				found = true
			}
		}
		return !found
	})
	return found
}

// isPackageVar reports an identifier that names a package-level variable and
// that no local declaration shadows.
func (a *accessorShapes) isPackageVar(id *ast.Ident) bool {
	if id == nil {
		return false
	}
	if _, ok := a.pkgVars[id.Name]; !ok {
		return false
	}
	if id.Obj == nil {
		return true
	}
	_, ok := a.topLevel[id.Obj.Decl]
	return ok
}

// firstValueResult returns the position of the first result that isn't an
// error, and the number of results.
func firstValueResult(results *ast.FieldList) (at, total int) {
	at = -1
	for _, field := range results.List {
		n := len(field.Names)
		if n == 0 {
			n = 1
		}
		if at < 0 && !isErrorType(field.Type) {
			at = total
		}
		total += n
	}
	return at, total
}

func isErrorType(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == errorTypeName
}

// rootIdent returns the variable an expression reads, through &v, *v, v.f
// and v.Load(), or nil for any other expression.
func rootIdent(expr ast.Expr) *ast.Ident {
	for {
		switch x := expr.(type) {
		case *ast.Ident:
			return x
		case *ast.ParenExpr:
			expr = x.X
		case *ast.StarExpr:
			expr = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return nil
			}
			expr = x.X
		case *ast.SelectorExpr:
			expr = x.X
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != accessorLoad || len(x.Args) != 0 {
				return nil
			}
			expr = sel.X
		default:
			return nil
		}
	}
}
