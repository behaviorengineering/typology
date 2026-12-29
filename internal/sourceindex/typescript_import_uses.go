package sourceindex

import (
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// tsAllNames is the name of an import or export that takes every name.
const tsAllNames = "*"

// tsThisName is the name of the object a method runs on.
const tsThisName = "this"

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
	uses     map[string]*specUse
	bindings map[string]*tsBinding
	// locals and thisFields map parameters, variables and class fields to
	// the imported type they are declared with.
	locals     map[string]tsImportedType
	thisFields map[string]tsImportedType
}

// collectTSImportUses adds what one file uses from each import specifier to
// uses. It reads static import statements and re-export statements such as
// export { Runtime } from './runtime'. Names go by spelling, so a use of a local
// variable that shadows an import still counts as a use of the import.
func collectTSImportUses(file *meaning.File, uses map[string]*specUse) {
	f := &tsFileUses{
		uses:       uses,
		bindings:   map[string]*tsBinding{},
		locals:     map[string]tsImportedType{},
		thisFields: map[string]tsImportedType{},
	}
	for _, decl := range file.Decls {
		switch v := decl.(type) {
		case *meaning.Import:
			f.readImport(v)
		case *meaning.Export:
			f.readExport(v)
		}
	}
	if len(f.bindings) == 0 {
		return
	}
	for _, decl := range file.Decls {
		meaning.Walk(decl, f.noteTypedDeclaration)
	}
	f.walkAll(file.Decls, false)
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

func (f *tsFileUses) use(spec string) *specUse {
	u := f.uses[spec]
	if u == nil {
		u = newSpecUse()
		f.uses[spec] = u
	}
	return u
}

// readImport records the names an import statement binds.
func (f *tsFileUses) readImport(imp *meaning.Import) {
	if imp.Path == "" {
		return
	}
	f.use(imp.Path)
	if imp.Name != "" {
		f.bindings[imp.Name] = &tsBinding{spec: imp.Path, namespace: true, typeOnly: imp.TypesOnly}
	}
	for _, m := range imp.Members {
		f.bindings[m.Local] = &tsBinding{spec: imp.Path, name: m.Name, typeOnly: imp.TypesOnly || m.TypeOnly}
	}
}

// readExport records the names a re-export statement brings in.
func (f *tsFileUses) readExport(e *meaning.Export) {
	if e.From == nil || e.From.Path == "" {
		return
	}
	u := f.use(e.From.Path)
	for _, m := range e.From.Members {
		if m.Name == tsAllNames {
			continue
		}
		u.names[m.Name] = struct{}{}
		if e.From.TypesOnly || m.TypeOnly {
			u.types[m.Name] = struct{}{}
		} else {
			u.values[m.Name] = struct{}{}
		}
	}
}

// noteTypedDeclaration records parameters, variables and class fields
// declared with an imported type, such as rt: Runtime. A constructor parameter
// can also be a class field, read as this.rt.
func (f *tsFileUses) noteTypedDeclaration(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Param:
		t, ok := f.importedType(v.Type)
		if !ok || v.Rest {
			break
		}
		for _, name := range v.Names {
			if name == tsThisName {
				continue
			}
			f.locals[name] = t
			if v.Keeps {
				f.thisFields[name] = t
			}
		}
	case *meaning.Assign:
		if name, ok := tsDeclaredName(v); ok {
			if t, ok := f.importedType(v.Type); ok {
				f.locals[name] = t
			}
		}
	case *meaning.TypeDef:
		if v.Body == nil {
			break
		}
		for _, member := range v.Body.Inner {
			field, ok := member.(*meaning.Field)
			if !ok {
				continue
			}
			if t, ok := f.importedType(field.Type); ok {
				for _, name := range field.Names {
					f.thisFields[name] = t
				}
			}
		}
	}
	return true
}

// importedType reports the imported type a written type names: Runtime,
// Runtime<T> or rt.Runtime.
func (f *tsFileUses) importedType(n meaning.Node) (tsImportedType, bool) {
	t, ok := n.(*meaning.Type)
	if !ok || t.Form != meaning.FormNamed {
		return tsImportedType{}, false
	}
	name := t.Name
	if t.Package != nil {
		name = t.Package.Text
	}
	b, ok := f.bindings[name]
	if !ok || b.namespace != (t.Package != nil) {
		return tsImportedType{}, false
	}
	if b.namespace {
		return tsImportedType{spec: b.spec, name: t.Name}, true
	}
	return tsImportedType{spec: b.spec, name: b.name}, true
}

func (f *tsFileUses) walkAll(list []meaning.Node, inTypeOf bool) {
	for _, n := range list {
		f.walk(n, inTypeOf)
	}
}

// walk marks each binding the file uses as a value or as a type, and
// records the members read on imported names. The flag inTypeOf is set
// inside typeof in a type position, where a value name is used as a type.
func (f *tsFileUses) walk(n meaning.Node, inTypeOf bool) {
	switch v := n.(type) {
	case nil:
		return
	case *meaning.Export:
		if v.From != nil {
			return
		}
		for _, m := range v.Members {
			f.noteName(m.Name, inTypeOf)
		}
	case *meaning.Type:
		f.noteType(v)
		inTypeOf = inTypeOf || v.Form == meaning.FormOf
	case *meaning.Name:
		f.noteName(v.Text, inTypeOf)
	case *meaning.Member:
		f.readMember(v, inTypeOf)
	case *meaning.Param:
		f.walkAll(v.Decorators, inTypeOf)
		f.walkDeclared(v.Pattern, inTypeOf)
		f.walk(v.Type, inTypeOf)
		f.walk(v.Default, inTypeOf)
		return
	case *meaning.Assign:
		if v.Declares {
			for _, target := range v.Targets {
				f.walkDeclared(target, inTypeOf)
			}
			f.walk(v.Type, inTypeOf)
			f.walkAll(v.Values, inTypeOf)
			return
		}
	}
	f.walkAll(n.Parts(), inTypeOf)
}

// walkDeclared walks what a declaration takes a value apart into. The names it
// declares are no use of an import, but a default value or a computed key can be.
func (f *tsFileUses) walkDeclared(n meaning.Node, inTypeOf bool) {
	switch v := n.(type) {
	case nil, *meaning.Name:
	case *meaning.Collection:
		for _, item := range v.Items {
			f.walkDeclared(item, inTypeOf)
		}
	case *meaning.Pair:
		f.walk(v.Key, inTypeOf)
		f.walkDeclared(v.Value, inTypeOf)
	case *meaning.Spread:
		f.walkDeclared(v.Of, inTypeOf)
	case *meaning.Assign:
		for _, target := range v.Targets {
			f.walkDeclared(target, inTypeOf)
		}
		f.walkAll(v.Values, inTypeOf)
	default:
		f.walk(n, inTypeOf)
	}
}

func (f *tsFileUses) noteName(name string, inTypeOf bool) {
	b, ok := f.bindings[name]
	switch {
	case !ok || b.namespace:
	case inTypeOf:
		b.typed = true
	default:
		b.value = true
	}
}

// noteType records a type mentioned by name.
func (f *tsFileUses) noteType(t *meaning.Type) {
	if t.Form != meaning.FormNamed {
		return
	}
	if t.Package == nil {
		if b, ok := f.bindings[t.Name]; ok && !b.namespace {
			b.typed = true
		}
		return
	}
	if imported, ok := f.importedType(t); ok {
		u := f.use(imported.spec)
		u.names[imported.name] = struct{}{}
		u.types[imported.name] = struct{}{}
		return
	}
	// A named import such as an enum, in Season.Spring, is a type use. In
	// Season.Spring.Month it still counts as a value.
	first, _, deep := strings.Cut(t.Package.Text, ".")
	f.noteName(first, !deep)
}

// readMember records obj.member where obj is an imported name, a member of
// a namespace import, or a parameter, variable or this field of an
// imported type.
func (f *tsFileUses) readMember(m *meaning.Member, inTypeOf bool) {
	switch of := m.Of.(type) {
	case *meaning.Name:
		if b, ok := f.bindings[of.Text]; ok {
			u := f.use(b.spec)
			if !b.namespace {
				u.addField(b.name, m.Name)
				return
			}
			u.names[m.Name] = struct{}{}
			if inTypeOf {
				u.types[m.Name] = struct{}{}
			} else {
				u.values[m.Name] = struct{}{}
			}
			return
		}
		if t, ok := f.locals[of.Text]; ok {
			f.use(t.spec).addField(t.name, m.Name)
		}
	case *meaning.Member:
		inner, ok := of.Of.(*meaning.Name)
		if !ok {
			return
		}
		if inner.Text == tsThisName {
			if t, ok := f.thisFields[of.Name]; ok {
				f.use(t.spec).addField(t.name, m.Name)
			}
			return
		}
		if b, ok := f.bindings[inner.Text]; ok && b.namespace {
			f.use(b.spec).addField(of.Name, m.Name)
		}
	}
}
