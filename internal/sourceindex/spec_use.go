package sourceindex

// specUse is what one package uses from one import, across its files. The
// import graph merges the imports that resolve to the same package into one
// ImportUse. TypeScript keys it by import specifier, Python by the import as
// written.
type specUse struct {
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

func newSpecUse() *specUse {
	return &specUse{
		names:  map[string]struct{}{},
		values: map[string]struct{}{},
		types:  map[string]struct{}{},
		fields: map[string]map[string]struct{}{},
	}
}

// merge adds other's names, uses and fields to u.
func (u *specUse) merge(other *specUse) {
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

func (u *specUse) addField(name, member string) {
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
func (u *specUse) importUse() ImportUse {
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
