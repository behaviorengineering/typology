package sourceindex

import (
	"slices"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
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

func (c *containerShapes) add(f *meaning.File) {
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
				if isFrameworkContainerCall(v, aliases) {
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

// noteStores walks one declaration for a framework container kept beyond a
// local variable: in a struct field or in a package-level variable. A local
// variable that holds a new container is followed into either.
func (c *containerShapes) noteStores(decl meaning.Node, aliases map[string]string, topLevel map[meaning.Node]struct{}) {
	locals := map[string]struct{}{}
	fresh := func(n meaning.Node) bool {
		if name, ok := n.(*meaning.Name); ok {
			_, held := locals[name.Text]
			return held
		}
		return isFrameworkContainerCall(n, aliases)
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

// noteAssign records where a new framework container goes: a struct field
// keeps it, a local variable is followed, and a package-level variable keeps
// it once result confirms the name is declared at package level.
func (c *containerShapes) noteAssign(a *meaning.Assign, fresh func(meaning.Node) bool, locals map[string]struct{}, topLevel map[meaning.Node]struct{}) {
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

func (c *containerShapes) noteServiceBag(d *meaning.TypeDef, aliases map[string]string) {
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

// isFrameworkContainerCall reports a call such as dig.New() or do.New().
func isFrameworkContainerCall(n meaning.Node, aliases map[string]string) bool {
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
