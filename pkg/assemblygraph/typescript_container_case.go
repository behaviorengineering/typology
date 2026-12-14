package assemblygraph

import (
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// tsDefaultImport is the name a default import brings in.
const tsDefaultImport = "default"

// singletonRegistrationNames are the members and functions that register
// services into a TypeScript or Python container, besides any name that
// starts with register, such as registerSingleton or register_singleton.
var singletonRegistrationNames = map[string]struct{}{memberBind: {}, "provide": {}}

// registerPrefix starts the name of a registration member such as register,
// registerSingleton or register_singleton.
const registerPrefix = "register"

func isSingletonRegistration(name string) bool {
	return strings.HasPrefix(name, registerPrefix) || hasName(singletonRegistrationNames, name)
}

// singletonRules are the naming rules of one language's module singletons.
type singletonRules struct {
	// skip names an import the judgement can't read, such as a TypeScript
	// default import.
	skip          func(name string) bool
	isLifecycle   func(name string) bool
	isContainer   func(name string) bool
	isRegistering func(name string) bool
}

// tsSingletonRules are TypeScript's: typology doesn't read what a default
// export is, so the judgement skips it.
var tsSingletonRules = singletonRules{
	skip:          func(name string) bool { return name == tsDefaultImport },
	isLifecycle:   sourceindex.IsTypeScriptContainerLifecycle,
	isContainer:   sourceindex.IsTypeScriptContainerName,
	isRegistering: isSingletonRegistration,
}

// judgeTSContainerUse gives an edge from a TypeScript importer into a module
// singleton its case, as decision point 06 sets out.
func judgeTSContainerUse(use sourceindex.ImportUse, tgt sourceindex.PackageEvidence) containerJudgement {
	return judgeSingletonUse(use, tgt, tsSingletonRules)
}

// judgeSingletonUse gives an edge into a module singleton its case from the
// names the importer uses. A call to a lifecycle function such as
// createContainer, a value use of a container class such as new Container(),
// or a registration such as container.register makes it a root. Otherwise a
// member read on the exported container instance, such as container.get, or
// a call to a global accessor makes it a locator. Otherwise an edge whose
// names are all type uses is a parameter, so a type import never hides a
// locator in the same package. Any other names, such as a constant beside a
// type, leave it without a case: a folder often holds the container beside
// unrelated types.
func judgeSingletonUse(use sourceindex.ImportUse, tgt sourceindex.PackageEvidence, rules singletonRules) containerJudgement {
	types := nameSet(use.Types)
	funcs := nameSet(tgt.ExportedFuncs)
	vars := nameSet(tgt.ExportedVars)
	accessors := nameSet(tgt.GlobalAccessors)
	var reads []string
	creates, registers, values := false, false, false
	for _, name := range use.Names {
		if hasName(types, name) {
			continue
		}
		values = true
		if rules.skip != nil && rules.skip(name) {
			continue
		}
		switch {
		case hasName(funcs, name):
			switch {
			case rules.isLifecycle(name):
				creates = true
			case hasName(accessors, name):
				reads = append(reads, name+"()")
			case rules.isRegistering(name):
				registers = true
			}
		case !rules.isContainer(name):
			// A value that isn't the container, such as a constant.
		case hasName(vars, name):
			for _, member := range use.Fields[name] {
				if rules.isRegistering(member) {
					registers = true
				}
				reads = append(reads, name+"."+member)
			}
		default:
			// A container class used as a value: new Container().
			creates = true
		}
	}
	switch {
	case creates || registers:
		return containerJudgement{Case: CaseRoot}
	case len(reads) > 0:
		sort.Strings(reads)
		return containerJudgement{Case: CaseLocator, Accessors: reads}
	case len(use.Types) > 0 && !values:
		return containerJudgement{Case: CaseParameter, Fields: fieldsReadThrough(use, use.Types)}
	}
	return containerJudgement{}
}

// fieldsReadThrough returns the fields the importer reads through the named
// types, sorted and without repeats.
func fieldsReadThrough(use sourceindex.ImportUse, names []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, name := range names {
		for _, f := range use.Fields[name] {
			if _, ok := seen[f]; ok {
				continue
			}
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

func nameSet(names []string) map[string]struct{} {
	out := make(map[string]struct{}, len(names))
	for _, n := range names {
		out[n] = struct{}{}
	}
	return out
}
