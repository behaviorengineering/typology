package sourceindex

import "github.com/behaviorengineering/typology/internal/meaning"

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
	// WiresOnly are the Names used only in functions that register services in
	// a container, or are registered themselves, and take nothing out of one.
	// Go only.
	WiresOnly []string `json:"wiresOnly,omitempty"`
	// StoredFetch marks a dig container that the importer keeps in a field or
	// a variable and invokes outside such functions. Go only.
	StoredFetch bool `json:"storedFetch,omitempty"`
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
	trees []*meaning.File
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
	// working are the names used outside functions that only register services.
	working map[string]map[string]struct{}
	// storedFetch marks each path with a container that is kept and invoked.
	storedFetch map[string]struct{}
}

// aliasedFile is a file with the local names of its first-party imports, kept
// for the pass over struct field selectors.
type aliasedFile struct {
	file    *meaning.File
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
		working:      map[string]map[string]struct{}{},
		storedFetch:  map[string]struct{}{},
	}
}

func (s *importUseShapes) addFile(f *meaning.File) {
	aliases := map[string]string{}
	for _, imp := range f.Imports {
		alias := ""
		if imp.Alias {
			alias = imp.Name
		}
		s.addAlias(imp.Path, alias, aliases)
	}
	// Every file joins the struct field pass: a method in a file with no
	// first-party import can still read a field of an imported type.
	s.files = append(s.files, aliasedFile{file: f, aliases: aliases})
	if len(aliases) == 0 {
		return
	}
	typed := map[meaning.Node]importedType{} // parameter or variable declaration -> its imported type
	note := func(decl, typ meaning.Node) {
		s.noteTypes(typ, aliases)
		if t, ok := typeOf(typ, aliases); ok {
			typed[decl] = t
		}
	}
	walkTree(f, func(n meaning.Node) {
		if path, name, ok := qualified(n, aliases); ok {
			addName(s.names, path, name)
		}
		switch v := n.(type) {
		case *meaning.Param:
			if v.Rest {
				s.noteTypes(v.Type, aliases)
			} else {
				note(v, v.Type)
			}
		case *meaning.Field:
			note(v, v.Type)
			if t, ok := typed[v]; ok {
				s.noteStructField(v.Names, t)
			}
		case *meaning.ValueDef:
			note(v, v.Type)
		case *meaning.TypeDef:
			s.noteTypes(v.Type, aliases)
		case *meaning.Assertion:
			s.noteTypes(v.Type, aliases)
		case *meaning.Type:
			if v.Form == meaning.FormInterface {
				for _, member := range v.Inner {
					s.noteTypes(member, aliases)
				}
			}
		}
	})
	walkTree(f, func(n meaning.Node) {
		base, name, ok := treeSelector(n)
		if !ok {
			return
		}
		if id, ok := base.(*meaning.Name); ok && id.Decl != nil {
			if t, ok := typed[id.Decl]; ok {
				s.addField(t, name)
			}
		}
	})
}

func walkTree(f *meaning.File, visit func(meaning.Node)) {
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			visit(n)
			return true
		})
	}
}

func (s *importUseShapes) noteTypes(typ meaning.Node, aliases map[string]string) {
	meaning.Walk(typ, func(n meaning.Node) bool {
		if path, name, ok := qualified(n, aliases); ok {
			addName(s.types, path, name)
		}
		return true
	})
}

// noteFieldSelectors records selectors read through a struct field of an
// imported type, such as Store in s.rt.Store. Fields are matched by name,
// so a field of another type with the same name also counts.
func (s *importUseShapes) noteFieldSelectors() {
	if len(s.structFields) == 0 {
		return
	}
	for _, tf := range s.files {
		walkTree(tf.file, func(n meaning.Node) {
			outer, ok := n.(*meaning.Member)
			if !ok {
				return
			}
			inner, ok := outer.Of.(*meaning.Member)
			if !ok {
				return
			}
			if _, _, pkgRef := qualified(inner, tf.aliases); pkgRef {
				return
			}
			for t := range s.structFields[inner.Name] {
				s.addField(t, outer.Name)
			}
		})
	}
}

// noteWiring sorts the uses of each import by whether the function around them
// only registers services.
func (s *importUseShapes) noteWiring() {
	code := newWiringCode(s.files)
	for _, f := range s.files {
		for _, decl := range f.file.Decls {
			wires, fetches := code.judge(decl)
			meaning.Walk(decl, func(n meaning.Node) bool {
				if path, name, ok := qualified(n, f.aliases); ok && (!wires || fetches) {
					addName(s.working, path, name)
				}
				if call, ok := n.(*meaning.Call); ok && !wires {
					s.noteStoredFetch(call, f.aliases)
				}
				return true
			})
		}
	}
}

// noteStoredFetch records a call such as s.container.Invoke(run) on a dig
// container that is not a parameter of the function.
func (s *importUseShapes) noteStoredFetch(call *meaning.Call, aliases map[string]string) {
	m, ok := call.Callee.(*meaning.Member)
	if !ok || m.Name != nameInvoke {
		return
	}
	container := importedType{path: FrameworkDig, typeName: digContainerType}
	switch base := m.Of.(type) {
	case *meaning.Name:
		def, ok := base.Decl.(*meaning.ValueDef)
		if !ok {
			return
		}
		if t, ok := typeOf(def.Type, aliases); ok && t == container {
			s.storedFetch[FrameworkDig] = struct{}{}
		}
	case *meaning.Member:
		if _, ok := s.structFields[base.Name][container]; ok {
			s.storedFetch[FrameworkDig] = struct{}{}
		}
	}
}

// wiresOnly returns the names of path used only where services are registered.
func (s *importUseShapes) wiresOnly(path string) []string {
	only := map[string]struct{}{}
	for name := range s.names[path] {
		if _, ok := s.working[path][name]; !ok {
			only[name] = struct{}{}
		}
	}
	return sortedOrNil(only)
}

// qualified reports the import path of a selector such as rt.Default, where
// rt names a first-party import and no local declaration shadows it.
func qualified(n meaning.Node, aliases map[string]string) (path, name string, ok bool) {
	base, name, ok := treeSelector(n)
	if !ok {
		return "", "", false
	}
	id, ok := base.(*meaning.Name)
	if !ok || id.Decl != nil {
		return "", "", false
	}
	path, ok = aliases[id.Text]
	return path, name, ok
}

// typeOf reports the imported type of a declaration typed rt.Runtime or
// *rt.Runtime.
func typeOf(n meaning.Node, aliases map[string]string) (importedType, bool) {
	t, ok := treeDeref(n).(*meaning.Type)
	if !ok || !treePlainType(t) {
		return importedType{}, false
	}
	path, name, ok := qualified(t, aliases)
	return importedType{path: path, typeName: name}, ok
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

func (s *importUseShapes) addField(t importedType, selector string) {
	seen := s.fields[t]
	if seen == nil {
		seen = map[string]struct{}{}
		s.fields[t] = seen
	}
	seen[selector] = struct{}{}
}

// result returns the uses keyed by import path, given the package name of
// each first-party import path. Every first-party import has an entry, so a
// blank import shows as one that uses no names.
func (s *importUseShapes) result(local map[string]string) map[string]ImportUse {
	if s == nil {
		return nil
	}
	s.local = local
	for _, f := range s.trees {
		s.addFile(f)
	}
	s.noteFieldSelectors()
	if len(s.paths) == 0 {
		return nil
	}
	s.noteWiring()
	uses := make(map[string]ImportUse, len(s.paths))
	for path := range s.paths {
		_, dot := s.dots[path]
		_, stored := s.storedFetch[path]
		uses[path] = ImportUse{
			Names:       sortedOrNil(s.names[path]),
			Types:       sortedOrNil(s.types[path]),
			WiresOnly:   s.wiresOnly(path),
			StoredFetch: stored,
			Dot:         dot,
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
