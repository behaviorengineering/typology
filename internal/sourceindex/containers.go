package sourceindex

import (
	"go/ast"
	"go/token"
	"slices"
	"sort"
	"strings"
)

// constructorNew is the call that creates a DI container, and the prefix of a
// service bag's own constructor.
const constructorNew = "New"

// diFrameworkConstructors maps each DI framework import path to the calls
// that create a container.
var diFrameworkConstructors = map[string][]string{
	"go.uber.org/dig":         {constructorNew},
	"go.uber.org/fx":          {constructorNew},
	"github.com/samber/do":    {constructorNew, "NewWithOpts"},
	"github.com/samber/do/v2": {constructorNew, "NewWithOpts"},
}

// minServiceBagPackages is how many other first-party packages the fields of
// a named service bag must hold types from.
const minServiceBagPackages = 3

// containerShapes records the structure that marks a hand-written Go package
// as a dependency container: it keeps a DI framework container it creates, or
// it exports a container-named struct holding services from several
// first-party packages.
type containerShapes struct {
	// pkgVars are the package-level variable names across every file.
	pkgVars map[string]struct{}
	// assignedVars are names assigned a new framework container with "=",
	// kept when they turn out to be package-level variables.
	assignedVars   map[string]struct{}
	holdsFramework bool
	// bagPackages maps a container-named struct to the import paths its
	// fields hold types from.
	bagPackages map[string]map[string]struct{}
}

func newContainerShapes() containerShapes {
	return containerShapes{
		pkgVars:      map[string]struct{}{},
		assignedVars: map[string]struct{}{},
		bagPackages:  map[string]map[string]struct{}{},
	}
}

func (c *containerShapes) add(f *ast.File) {
	aliases := map[string]string{} // local name -> import path
	for _, imp := range f.Imports {
		aliases[importName(imp)] = strings.Trim(imp.Path.Value, `"`)
	}
	topLevel := map[any]struct{}{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			switch s := spec.(type) {
			case *ast.ValueSpec:
				topLevel[s] = struct{}{}
				for _, name := range s.Names {
					c.pkgVars[name.Name] = struct{}{}
				}
				for _, v := range s.Values {
					if isFrameworkContainerCall(v, aliases) {
						c.holdsFramework = true
					}
				}
			case *ast.TypeSpec:
				c.noteServiceBag(s, aliases)
			}
		}
	}
	for _, decl := range f.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body == nil {
			continue
		}
		c.noteStores(decl, aliases, topLevel)
	}
}

// noteStores walks one declaration for a framework container kept beyond a
// local variable: in a struct field or in a package-level variable. A local
// variable that holds a new container is followed into either.
func (c *containerShapes) noteStores(decl ast.Decl, aliases map[string]string, topLevel map[any]struct{}) {
	locals := map[string]struct{}{}
	fresh := func(e ast.Expr) bool {
		if id, ok := e.(*ast.Ident); ok {
			_, held := locals[id.Name]
			return held
		}
		return isFrameworkContainerCall(e, aliases)
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			c.noteAssign(x, fresh, locals, topLevel)
		case *ast.ValueSpec:
			if _, ok := topLevel[x]; ok {
				return true
			}
			for i, v := range x.Values {
				if i < len(x.Names) && fresh(v) {
					locals[x.Names[i].Name] = struct{}{}
				}
			}
		case *ast.KeyValueExpr:
			if fresh(x.Value) {
				c.holdsFramework = true
			}
		}
		return true
	})
}

// noteAssign records where a new framework container goes: a struct field
// keeps it, a local variable is followed, and a package-level variable keeps
// it once result confirms the name is declared at package level.
func (c *containerShapes) noteAssign(a *ast.AssignStmt, fresh func(ast.Expr) bool, locals map[string]struct{}, topLevel map[any]struct{}) {
	if (a.Tok != token.ASSIGN && a.Tok != token.DEFINE) || len(a.Lhs) != len(a.Rhs) {
		return
	}
	for i, rhs := range a.Rhs {
		if !fresh(rhs) {
			continue
		}
		switch lhs := a.Lhs[i].(type) {
		case *ast.SelectorExpr:
			c.holdsFramework = true
		case *ast.Ident:
			if lhs.Name == "_" {
				continue
			}
			if a.Tok == token.DEFINE || declaredInFunc(lhs, topLevel) {
				locals[lhs.Name] = struct{}{}
				continue
			}
			c.assignedVars[lhs.Name] = struct{}{}
		}
	}
}

// declaredInFunc reports an identifier the parser resolved to a declaration
// other than a package-level variable in the same file.
func declaredInFunc(id *ast.Ident, topLevel map[any]struct{}) bool {
	if id.Obj == nil {
		return false
	}
	_, pkgLevel := topLevel[id.Obj.Decl]
	return !pkgLevel
}

func (c *containerShapes) noteServiceBag(s *ast.TypeSpec, aliases map[string]string) {
	if !ast.IsExported(s.Name.Name) || !isContainerTypeName(s.Name.Name) {
		return
	}
	st, ok := s.Type.(*ast.StructType)
	if !ok || st.Fields == nil {
		return
	}
	pkgs := c.bagPackages[s.Name.Name]
	if pkgs == nil {
		pkgs = map[string]struct{}{}
		c.bagPackages[s.Name.Name] = pkgs
	}
	for _, field := range st.Fields.List {
		ast.Inspect(field.Type, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok {
				if path, ok := aliases[id.Name]; ok {
					pkgs[path] = struct{}{}
				}
			}
			return false
		})
	}
}

// result reports whether the package keeps a framework container it creates,
// and the import paths each container-named struct's fields hold types from.
func (c *containerShapes) result() (holdsFramework bool, bagImports map[string][]string) {
	holdsFramework = c.holdsFramework
	for name := range c.assignedVars {
		if _, ok := c.pkgVars[name]; ok {
			holdsFramework = true
		}
	}
	for name, pkgs := range c.bagPackages {
		if bagImports == nil {
			bagImports = map[string][]string{}
		}
		bagImports[name] = sortedKeys(pkgs)
	}
	return holdsFramework, bagImports
}

// firstPartyServiceBags keeps the container-named structs whose fields hold
// types from enough first-party packages, those under one of modulePaths.
func firstPartyServiceBags(bagImports map[string][]string, modulePaths []string) []string {
	var bags []string
	for name, paths := range bagImports {
		n := 0
		for _, path := range paths {
			if underModule(path, modulePaths) {
				n++
			}
		}
		if n >= minServiceBagPackages {
			bags = append(bags, name)
		}
	}
	sort.Strings(bags)
	return bags
}

func underModule(importPath string, modulePaths []string) bool {
	for _, mod := range modulePaths {
		if importPath == mod || strings.HasPrefix(importPath, mod+"/") {
			return true
		}
	}
	return false
}

// isFrameworkContainerCall reports a call such as dig.New() or do.New().
func isFrameworkContainerCall(expr ast.Expr, aliases map[string]string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return isContainerConstructor(aliases[id.Name], sel.Sel.Name)
}

func isContainerConstructor(from, name string) bool {
	return slices.Contains(diFrameworkConstructors[from], name)
}

// isContainerTypeName reports the type names a dependency container goes by.
// Registry, App and Environment name other things too often to count.
func isContainerTypeName(name string) bool {
	switch name {
	case "Runtime", "Container", "DIContainer":
		return true
	}
	return strings.HasSuffix(name, "Runtime") || strings.HasSuffix(name, "Container")
}

// importName is the name a file uses for an import: its alias, or else the
// last path element, skipping a major version suffix such as /v2.
func importName(imp *ast.ImportSpec) string {
	if imp.Name != nil {
		return importAlias(imp)
	}
	return lastImportElement(strings.Trim(imp.Path.Value, `"`))
}

// lastImportElement is the last element of an import path that is not a major
// version.
func lastImportElement(path string) string {
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if len(parts) > 1 && isMajorVersion(last) {
		return parts[len(parts)-2]
	}
	return last
}

func isMajorVersion(elem string) bool {
	if len(elem) < 2 || elem[0] != 'v' {
		return false
	}
	for _, r := range elem[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
