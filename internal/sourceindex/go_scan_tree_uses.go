package sourceindex

import "github.com/behaviorengineering/typology/internal/meaning"

// treeAliases is a file of the shared tree with the local names of its
// first-party imports.
type treeAliases struct {
	file    *meaning.File
	aliases map[string]string
}

// addTree is addFile over the shared tree.
func (s *importUseShapes) addTree(f *meaning.File) {
	aliases := map[string]string{}
	for _, imp := range f.Imports {
		alias := ""
		if imp.Alias {
			alias = imp.Name
		}
		s.addAlias(imp.Path, alias, aliases)
	}
	s.treeFiles = append(s.treeFiles, treeAliases{file: f, aliases: aliases})
	if len(aliases) == 0 {
		return
	}
	typed := map[meaning.Node]importedType{} // parameter or variable declaration -> its imported type
	note := func(decl, typ meaning.Node) {
		s.noteTreeTypes(typ, aliases)
		if t, ok := treeTypeOf(typ, aliases); ok {
			typed[decl] = t
		}
	}
	walkTree(f, func(n meaning.Node) {
		if path, name, ok := treeQualified(n, aliases); ok {
			addName(s.names, path, name)
		}
		switch v := n.(type) {
		case *meaning.Param:
			if v.Rest {
				s.noteTreeTypes(v.Type, aliases)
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
			s.noteTreeTypes(v.Type, aliases)
		case *meaning.Assertion:
			s.noteTreeTypes(v.Type, aliases)
		case *meaning.Type:
			if v.Form == meaning.FormInterface {
				for _, member := range v.Inner {
					s.noteTreeTypes(member, aliases)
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

func (s *importUseShapes) noteTreeTypes(typ meaning.Node, aliases map[string]string) {
	meaning.Walk(typ, func(n meaning.Node) bool {
		if path, name, ok := treeQualified(n, aliases); ok {
			addName(s.types, path, name)
		}
		return true
	})
}

// noteTreeFieldSelectors is noteFieldSelectors over the shared tree.
func (s *importUseShapes) noteTreeFieldSelectors() {
	if len(s.structFields) == 0 {
		return
	}
	for _, tf := range s.treeFiles {
		walkTree(tf.file, func(n meaning.Node) {
			outer, ok := n.(*meaning.Member)
			if !ok {
				return
			}
			inner, ok := outer.Of.(*meaning.Member)
			if !ok {
				return
			}
			if _, _, pkgRef := treeQualified(inner, tf.aliases); pkgRef {
				return
			}
			for t := range s.structFields[inner.Name] {
				s.addField(t, outer.Name)
			}
		})
	}
}

// treeQualified is qualified over the shared tree.
func treeQualified(n meaning.Node, aliases map[string]string) (path, name string, ok bool) {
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

// treeTypeOf is typeOf over the shared tree.
func treeTypeOf(n meaning.Node, aliases map[string]string) (importedType, bool) {
	t, ok := treeDeref(n).(*meaning.Type)
	if !ok || !treePlainType(t) {
		return importedType{}, false
	}
	path, name, ok := treeQualified(t, aliases)
	return importedType{path: path, typeName: name}, ok
}
