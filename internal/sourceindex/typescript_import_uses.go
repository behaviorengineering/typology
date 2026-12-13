package sourceindex

import (
	"strings"

	gts "github.com/odvcencio/gotreesitter"
)

// tsDefaultExport is the name a default import brings in.
const tsDefaultExport = "default"

// Tree-sitter node types the import reader matches.
const (
	tsExportStatement      = "export_statement"
	tsPublicField          = "public_field_definition"
	tsTypeIdentifier       = "type_identifier"
	tsNestedTypeIdentifier = "nested_type_identifier"
	tsMemberExpression     = "member_expression"
	tsOptionalMember       = "optional_member_expression"
	tsImportStatement      = "import_statement"
)

// tsTypeKeyword is the anonymous child that marks import type, export type
// and type on one specifier.
const tsTypeKeyword = "type"

// tsSpecUse is what one package uses from one import specifier, across its
// files. The import graph merges the specifiers that resolve to the same
// package into one ImportUse.
type tsSpecUse struct {
	// names are the names the package brings in from the specifier.
	names map[string]struct{}
	// values are the names some file uses as a value at runtime.
	values map[string]struct{}
	// types are the names some file uses as a type: imported with type, or
	// used only in type positions in that file.
	types map[string]struct{}
	// fields maps an imported name to the members read on it, or on a
	// parameter, variable or class field of that type.
	fields map[string]map[string]struct{}
}

func newTSSpecUse() *tsSpecUse {
	return &tsSpecUse{
		names:  map[string]struct{}{},
		values: map[string]struct{}{},
		types:  map[string]struct{}{},
		fields: map[string]map[string]struct{}{},
	}
}

// merge adds other's names, uses and fields to u.
func (u *tsSpecUse) merge(other *tsSpecUse) {
	if other == nil {
		return
	}
	for _, pair := range [][2]map[string]struct{}{
		{u.names, other.names}, {u.values, other.values}, {u.types, other.types},
	} {
		for k := range pair[1] {
			pair[0][k] = struct{}{}
		}
	}
	for name, members := range other.fields {
		for m := range members {
			u.addField(name, m)
		}
	}
}

func (u *tsSpecUse) addField(name, member string) {
	set := u.fields[name]
	if set == nil {
		set = map[string]struct{}{}
		u.fields[name] = set
	}
	set[member] = struct{}{}
}

// importUse returns the ImportUse. A name is a type use only when no file of
// the package uses it as a value, because a value use keeps the import at
// runtime.
func (u *tsSpecUse) importUse() ImportUse {
	if u == nil {
		return ImportUse{}
	}
	typeOnly := map[string]struct{}{}
	for name := range u.types {
		if _, ok := u.values[name]; !ok {
			typeOnly[name] = struct{}{}
		}
	}
	use := ImportUse{Names: sortedOrNil(u.names), Types: sortedOrNil(typeOnly)}
	for name, members := range u.fields {
		if use.Fields == nil {
			use.Fields = map[string][]string{}
		}
		use.Fields[name] = sortedOrNil(members)
	}
	return use
}

// tsBinding is one local name an import statement binds in a file.
type tsBinding struct {
	spec string
	// name is the export name: the imported name, or default. It is empty
	// for a namespace import, whose names are the members selected on it.
	name      string
	namespace bool
	typeOnly  bool
	// value and typed record how the file uses the binding.
	value, typed bool
}

// tsImportedType is a type from an import, such as Runtime or rt.Runtime.
type tsImportedType struct {
	spec string
	name string
}

// tsFileUses reads what one file uses from each of its imports.
type tsFileUses struct {
	lang     *gts.Language
	src      []byte
	uses     map[string]*tsSpecUse
	bindings map[string]*tsBinding
	// locals and thisFields map parameters, variables and class fields to
	// the imported type they are declared with.
	locals     map[string]tsImportedType
	thisFields map[string]tsImportedType
}

// collectTSImportUses adds what the file at root uses from each import
// specifier to uses. It reads static import statements and re-export
// statements such as export { Runtime } from './runtime'. Names come from the syntax alone, so a local declaration that
// shadows an import still counts as a use of it.
func collectTSImportUses(root *gts.Node, lang *gts.Language, src []byte, uses map[string]*tsSpecUse) {
	if root == nil {
		return
	}
	f := &tsFileUses{
		lang:       lang,
		src:        src,
		uses:       uses,
		bindings:   map[string]*tsBinding{},
		locals:     map[string]tsImportedType{},
		thisFields: map[string]tsImportedType{},
	}
	for i := 0; i < root.NamedChildCount(); i++ {
		f.readStatement(root.NamedChild(i))
	}
	if len(f.bindings) == 0 {
		return
	}
	f.noteTypedDeclarations(root)
	f.walk(root, false)
	for _, b := range f.bindings {
		if b.namespace {
			continue
		}
		u := f.use(b.spec)
		u.names[b.name] = struct{}{}
		switch {
		case b.typeOnly, b.typed && !b.value:
			u.types[b.name] = struct{}{}
		case b.value:
			u.values[b.name] = struct{}{}
		}
	}
}

func (f *tsFileUses) use(spec string) *tsSpecUse {
	u := f.uses[spec]
	if u == nil {
		u = newTSSpecUse()
		f.uses[spec] = u
	}
	return u
}

// readStatement records the bindings of a top-level import statement, and
// the names a re-export statement brings in.
func (f *tsFileUses) readStatement(n *gts.Node) {
	if n == nil {
		return
	}
	typ := n.Type(f.lang)
	if typ != "import_statement" && typ != "export_statement" {
		return
	}
	srcNode := n.ChildByFieldName("source", f.lang)
	if srcNode == nil {
		return
	}
	spec := unquoteTSString(srcNode.Text(f.src))
	if spec == "" {
		return
	}
	u := f.use(spec)
	typeOnly := hasTSAnonChild(n, f.lang, tsTypeKeyword)
	for i := 0; i < n.NamedChildCount(); i++ {
		child := n.NamedChild(i)
		switch child.Type(f.lang) {
		case "import_clause":
			f.readImportClause(child, spec, typeOnly)
		case "export_clause":
			for j := 0; j < child.NamedChildCount(); j++ {
				es := child.NamedChild(j)
				name := tsFieldName(es, f.lang, f.src)
				if es.Type(f.lang) != "export_specifier" || name == "" {
					continue
				}
				u.names[name] = struct{}{}
				if typeOnly || hasTSAnonChild(es, f.lang, tsTypeKeyword) {
					u.types[name] = struct{}{}
				} else {
					u.values[name] = struct{}{}
				}
			}
		}
	}
}

func (f *tsFileUses) readImportClause(clause *gts.Node, spec string, typeOnly bool) {
	for i := 0; i < clause.NamedChildCount(); i++ {
		child := clause.NamedChild(i)
		switch child.Type(f.lang) {
		case tsIdentifierNode:
			f.bindings[child.Text(f.src)] = &tsBinding{spec: spec, name: tsDefaultExport, typeOnly: typeOnly}
		case "namespace_import":
			for j := 0; j < child.NamedChildCount(); j++ {
				if id := child.NamedChild(j); id.Type(f.lang) == tsIdentifierNode {
					f.bindings[id.Text(f.src)] = &tsBinding{spec: spec, namespace: true, typeOnly: typeOnly}
				}
			}
		case "named_imports":
			for j := 0; j < child.NamedChildCount(); j++ {
				is := child.NamedChild(j)
				if is.Type(f.lang) != "import_specifier" {
					continue
				}
				name := tsFieldName(is, f.lang, f.src)
				if name == "" {
					continue
				}
				local := name
				if alias := is.ChildByFieldName("alias", f.lang); alias != nil {
					local = alias.Text(f.src)
				}
				f.bindings[local] = &tsBinding{
					spec:     spec,
					name:     name,
					typeOnly: typeOnly || hasTSAnonChild(is, f.lang, tsTypeKeyword),
				}
			}
		}
	}
}

// noteTypedDeclarations records parameters, variables and class fields
// declared with an imported type, such as rt: Runtime. A parameter with an
// accessibility modifier or readonly is also a class field, read as this.rt.
func (f *tsFileUses) noteTypedDeclarations(n *gts.Node) {
	if n == nil {
		return
	}
	switch n.Type(f.lang) {
	case "required_parameter", "optional_parameter":
		pattern := n.ChildByFieldName("pattern", f.lang)
		if t, ok := f.importedType(n.ChildByFieldName("type", f.lang)); ok && pattern != nil && pattern.Type(f.lang) == tsIdentifierNode {
			name := pattern.Text(f.src)
			f.locals[name] = t
			if isTSParameterProperty(n, f.lang) {
				f.thisFields[name] = t
			}
		}
	case "variable_declarator":
		name := n.ChildByFieldName("name", f.lang)
		if t, ok := f.importedType(n.ChildByFieldName("type", f.lang)); ok && name != nil && name.Type(f.lang) == tsIdentifierNode {
			f.locals[name.Text(f.src)] = t
		}
	case tsPublicField:
		if t, ok := f.importedType(n.ChildByFieldName("type", f.lang)); ok {
			if name := tsFieldName(n, f.lang, f.src); name != "" {
				f.thisFields[name] = t
			}
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		f.noteTypedDeclarations(n.NamedChild(i))
	}
}

// importedType reports the imported type a type annotation names: Runtime,
// Runtime<T> or rt.Runtime.
func (f *tsFileUses) importedType(n *gts.Node) (tsImportedType, bool) {
	for n != nil {
		switch n.Type(f.lang) {
		case "type_annotation":
			n = n.NamedChild(0)
		case "generic_type":
			n = n.ChildByFieldName("name", f.lang)
		case tsTypeIdentifier:
			b, ok := f.bindings[n.Text(f.src)]
			if !ok || b.namespace {
				return tsImportedType{}, false
			}
			return tsImportedType{spec: b.spec, name: b.name}, true
		case tsNestedTypeIdentifier:
			return f.namespaceMember(n)
		default:
			return tsImportedType{}, false
		}
	}
	return tsImportedType{}, false
}

// namespaceMember reports rt.Runtime in a type, where rt is a namespace import.
func (f *tsFileUses) namespaceMember(n *gts.Node) (tsImportedType, bool) {
	module := n.ChildByFieldName("module", f.lang)
	name := n.ChildByFieldName("name", f.lang)
	if module == nil || name == nil || module.Type(f.lang) != tsIdentifierNode {
		return tsImportedType{}, false
	}
	b, ok := f.bindings[module.Text(f.src)]
	if !ok || !b.namespace {
		return tsImportedType{}, false
	}
	return tsImportedType{spec: b.spec, name: name.Text(f.src)}, true
}

// walk marks each binding the file uses as a value or as a type, and
// records the members read on imported names. The flag inTypeQuery is set
// inside typeof in a type position, where a value name is used as a type.
func (f *tsFileUses) walk(n *gts.Node, inTypeQuery bool) {
	if n == nil {
		return
	}
	switch n.Type(f.lang) {
	case tsImportStatement:
		return
	case tsExportStatement:
		if n.ChildByFieldName("source", f.lang) != nil {
			return
		}
	case "type_query":
		inTypeQuery = true
	case tsNestedTypeIdentifier:
		if t, ok := f.namespaceMember(n); ok {
			u := f.use(t.spec)
			u.names[t.name] = struct{}{}
			u.types[t.name] = struct{}{}
			return
		}
		// A named import such as an enum, in Season.Spring, is a type use.
		if module := n.ChildByFieldName("module", f.lang); module != nil && module.Type(f.lang) == tsIdentifierNode {
			if b, ok := f.bindings[module.Text(f.src)]; ok && !b.namespace {
				b.typed = true
				return
			}
		}
	case tsTypeIdentifier:
		if b, ok := f.bindings[n.Text(f.src)]; ok && !b.namespace {
			b.typed = true
		}
	case tsIdentifierNode, "shorthand_property_identifier":
		if b, ok := f.bindings[n.Text(f.src)]; ok && !b.namespace {
			if inTypeQuery {
				b.typed = true
			} else {
				b.value = true
			}
		}
	case tsMemberExpression:
		f.readMember(n, inTypeQuery)
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		f.walk(n.NamedChild(i), inTypeQuery)
	}
}

// readMember records obj.member where obj is an imported name, a member of
// a namespace import, or a parameter, variable or this field of an
// imported type.
func (f *tsFileUses) readMember(n *gts.Node, inTypeQuery bool) {
	obj := n.ChildByFieldName("object", f.lang)
	prop := n.ChildByFieldName("property", f.lang)
	if obj == nil || prop == nil {
		return
	}
	member := prop.Text(f.src)
	switch obj.Type(f.lang) {
	case tsIdentifierNode:
		name := obj.Text(f.src)
		if b, ok := f.bindings[name]; ok {
			u := f.use(b.spec)
			if !b.namespace {
				u.addField(b.name, member)
				return
			}
			u.names[member] = struct{}{}
			if inTypeQuery {
				u.types[member] = struct{}{}
			} else {
				u.values[member] = struct{}{}
			}
			return
		}
		if t, ok := f.locals[name]; ok {
			f.use(t.spec).addField(t.name, member)
		}
	case tsMemberExpression:
		inner := obj.ChildByFieldName("object", f.lang)
		innerProp := obj.ChildByFieldName("property", f.lang)
		if inner == nil || innerProp == nil {
			return
		}
		field := innerProp.Text(f.src)
		switch inner.Type(f.lang) {
		case tsIdentifierNode:
			if b, ok := f.bindings[inner.Text(f.src)]; ok && b.namespace {
				f.use(b.spec).addField(field, member)
			}
		case "this":
			if t, ok := f.thisFields[field]; ok {
				f.use(t.spec).addField(t.name, member)
			}
		}
	}
}

// isTSParameterProperty reports a constructor parameter that is also a class
// field: one with public, private, protected or readonly.
func isTSParameterProperty(n *gts.Node, lang *gts.Language) bool {
	for i := 0; i < n.ChildCount(); i++ {
		switch n.Child(i).Type(lang) {
		case "accessibility_modifier", "readonly":
			return true
		}
	}
	return false
}

// hasTSAnonChild reports a direct unnamed child token such as type.
func hasTSAnonChild(n *gts.Node, lang *gts.Language, token string) bool {
	for i := 0; i < n.ChildCount(); i++ {
		child := n.Child(i)
		if !child.IsNamed() && strings.TrimSpace(child.Type(lang)) == token {
			return true
		}
	}
	return false
}
