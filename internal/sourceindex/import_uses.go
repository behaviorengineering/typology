package sourceindex

import (
	"go/ast"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// ImportUse is what one Go, Python or TypeScript package uses from a first-party
// package it imports. The edge into that package reads it to tell a call to
// a constructor or a global accessor from a package that only names its
// types.
type ImportUse struct {
	// Names are the identifiers the importer selects from the import, such
	// as Default in rt.Default(). In TypeScript they are the names an import
	// or re-export statement brings in, default for a default import,
	// and the members selected on a namespace import. In Python they are
	// the names a from import brings in, and the attributes read on an
	// imported module.
	Names []string `json:"names,omitempty"`
	// Types are the Names that appear as types: in signatures, struct
	// fields, variable declarations and type assertions. In TypeScript they
	// are the names no file uses as a value: imported with type, or used
	// only in type positions. In Python they are the names used only in
	// annotations, and every name imported under if TYPE_CHECKING:.
	Types []string `json:"types,omitempty"`
	// Fields maps an imported type name to the selectors read on
	// parameters, variables and struct fields of that type, such as Store in
	// rt.Store. In TypeScript and Python it also maps an imported instance
	// to the members read on it, such as get in container.get.
	Fields map[string][]string `json:"fields,omitempty"`
	// Dot marks a dot import, whose names can't be told apart from the
	// importer's own.
	Dot bool `json:"dot,omitempty"`
	// Typed marks Fields that came from the type checker rather than the
	// syntax scan, including an empty list it checked.
	Typed bool `json:"typed,omitempty"`
}

// importedType is a type from a first-party import, such as rt.Runtime.
type importedType struct {
	path     string
	typeName string
}

// importUseShapes records, for every first-party import of one package, the
// names the package uses from it. The scan adds each parsed file, and the
// index build calls result once it knows every first-party package's name.
type importUseShapes struct {
	parsed []*ast.File
	// local maps each first-party import path to its package name.
	local  map[string]string
	paths  map[string]struct{}
	dots   map[string]struct{}
	names  map[string]map[string]struct{}
	types  map[string]map[string]struct{}
	fields map[importedType]map[string]struct{}
	// structFields maps a struct field name to the imported types fields of
	// that name hold, across every file of the package.
	structFields map[string]map[importedType]struct{}
	files        []aliasedFile
	// trees are the files of a package read through the shared tree, which has
	// no parsed ones.
	trees     []*meaning.File
	treeFiles []treeAliases
}

// aliasedFile is a parsed file with the local names of its first-party
// imports, kept for the pass over struct field selectors.
type aliasedFile struct {
	file    *ast.File
	aliases map[string]string
}

func newImportUseShapes() *importUseShapes {
	return &importUseShapes{
		paths:        map[string]struct{}{},
		dots:         map[string]struct{}{},
		names:        map[string]map[string]struct{}{},
		types:        map[string]map[string]struct{}{},
		fields:       map[importedType]map[string]struct{}{},
		structFields: map[string]map[importedType]struct{}{},
	}
}

func (s *importUseShapes) add(f *ast.File) {
	s.parsed = append(s.parsed, f)
}

func (s *importUseShapes) addFile(f *ast.File) {
	aliases := s.fileAliases(f)
	// Every file joins the struct field pass: a method in a file with no
	// first-party import can still read a field of an imported type.
	s.files = append(s.files, aliasedFile{file: f, aliases: aliases})
	if len(aliases) == 0 {
		return
	}
	typed := map[any]importedType{} // parameter or variable declaration -> its imported type
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if path, ok := qualified(x, aliases); ok {
				addName(s.names, path, x.Sel.Name)
			}
		case *ast.Field:
			s.noteTypes(x.Type, aliases)
			if t, ok := typeOf(x.Type, aliases); ok {
				typed[x] = t
			}
		case *ast.ValueSpec:
			s.noteTypes(x.Type, aliases)
			if t, ok := typeOf(x.Type, aliases); ok {
				typed[x] = t
			}
		case *ast.TypeSpec:
			s.noteTypes(x.Type, aliases)
		case *ast.TypeAssertExpr:
			s.noteTypes(x.Type, aliases)
		case *ast.StructType:
			s.noteStructFields(x, aliases)
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj == nil {
			return true
		}
		if t, ok := typed[id.Obj.Decl]; ok {
			s.addField(t, sel.Sel.Name)
		}
		return true
	})
}

// fileAliases returns the local name of each first-party import in f, and
// records every first-party import, blank and dot imports included.
func (s *importUseShapes) fileAliases(f *ast.File) map[string]string {
	aliases := map[string]string{}
	for _, imp := range f.Imports {
		alias := ""
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		s.addAlias(strings.Trim(imp.Path.Value, `"`), alias, aliases)
	}
	return aliases
}

// addAlias records one import when it is first-party, under the alias the file
// gives it, or "".
func (s *importUseShapes) addAlias(path, alias string, aliases map[string]string) {
	name, ok := s.local[path]
	if !ok {
		return
	}
	s.paths[path] = struct{}{}
	switch alias {
	case "":
		aliases[name] = path
	case "_":
	case ".":
		s.dots[path] = struct{}{}
	default:
		aliases[alias] = path
	}
}

func (s *importUseShapes) noteTypes(expr ast.Expr, aliases map[string]string) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if path, ok := qualified(sel, aliases); ok {
				addName(s.types, path, sel.Sel.Name)
			}
		}
		return true
	})
}

func (s *importUseShapes) noteStructFields(st *ast.StructType, aliases map[string]string) {
	if st.Fields == nil {
		return
	}
	for _, field := range st.Fields.List {
		t, ok := typeOf(field.Type, aliases)
		if !ok {
			continue
		}
		s.noteStructField(identNames(field.Names), t)
	}
}

func (s *importUseShapes) noteStructField(names []string, t importedType) {
	for _, name := range names {
		held := s.structFields[name]
		if held == nil {
			held = map[importedType]struct{}{}
			s.structFields[name] = held
		}
		held[t] = struct{}{}
	}
}

func identNames(ids []*ast.Ident) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Name)
	}
	return out
}

func (s *importUseShapes) addField(t importedType, selector string) {
	seen := s.fields[t]
	if seen == nil {
		seen = map[string]struct{}{}
		s.fields[t] = seen
	}
	seen[selector] = struct{}{}
}

// noteFieldSelectors records selectors read through a struct field of an
// imported type, such as Store in s.rt.Store. Fields are matched by name,
// so a field of another type with the same name also counts.
func (s *importUseShapes) noteFieldSelectors() {
	if len(s.structFields) == 0 {
		return
	}
	for _, af := range s.files {
		ast.Inspect(af.file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			inner, ok := sel.X.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if _, pkgRef := qualified(inner, af.aliases); pkgRef {
				return true
			}
			for t := range s.structFields[inner.Sel.Name] {
				s.addField(t, sel.Sel.Name)
			}
			return true
		})
	}
}

// result returns the uses keyed by import path, given the package name of
// each first-party import path. Every first-party import has an entry, so a
// blank import shows as one that uses no names.
func (s *importUseShapes) result(local map[string]string) map[string]ImportUse {
	if s == nil {
		return nil
	}
	s.local = local
	for _, f := range s.parsed {
		s.addFile(f)
	}
	for _, f := range s.trees {
		s.addTree(f)
	}
	s.noteFieldSelectors()
	s.noteTreeFieldSelectors()
	if len(s.paths) == 0 {
		return nil
	}
	uses := make(map[string]ImportUse, len(s.paths))
	for path := range s.paths {
		_, dot := s.dots[path]
		uses[path] = ImportUse{
			Names: sortedOrNil(s.names[path]),
			Types: sortedOrNil(s.types[path]),
			Dot:   dot,
		}
	}
	for t, selectors := range s.fields {
		use := uses[t.path]
		if use.Fields == nil {
			use.Fields = map[string][]string{}
		}
		use.Fields[t.typeName] = sortedOrNil(selectors)
		uses[t.path] = use
	}
	return uses
}

// qualified reports the import path of a selector such as rt.Default, where
// rt names a first-party import and no local declaration shadows it.
func qualified(sel *ast.SelectorExpr, aliases map[string]string) (string, bool) {
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Obj != nil {
		return "", false
	}
	path, ok := aliases[id.Name]
	return path, ok
}

// typeOf reports the imported type of a declaration typed rt.Runtime or
// *rt.Runtime.
func typeOf(expr ast.Expr, aliases map[string]string) (importedType, bool) {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return importedType{}, false
	}
	path, ok := qualified(sel, aliases)
	if !ok {
		return importedType{}, false
	}
	return importedType{path: path, typeName: sel.Sel.Name}, true
}

// sortedOrNil returns the sorted keys of set, or nil when it is empty, so an
// unused list stays out of the JSON.
func sortedOrNil(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	return sortedKeys(set)
}

func addName(into map[string]map[string]struct{}, path, name string) {
	set := into[path]
	if set == nil {
		set = map[string]struct{}{}
		into[path] = set
	}
	set[name] = struct{}{}
}

// resolveImportUses re-keys uses from import paths to repository paths, and
// drops an import whose package was not scanned.
func resolveImportUses(uses map[string]ImportUse, repoPaths map[string]string) map[string]ImportUse {
	if len(uses) == 0 {
		return nil
	}
	out := make(map[string]ImportUse, len(uses))
	for importPath, use := range uses {
		if rel, ok := repoPaths[importPath]; ok {
			out[rel] = use
		}
	}
	return out
}
