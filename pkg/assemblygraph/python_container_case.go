package assemblygraph

import (
	"sort"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// pySingletonRules are Python's naming rules for module singletons.
var pySingletonRules = singletonRules{
	isLifecycle:   sourceindex.IsPythonContainerLifecycle,
	isContainer:   sourceindex.IsPythonContainerName,
	isRegistering: isSingletonRegistration,
}

// diContainerSetup are the members of a dependency-injector container that
// wire, override or start it, rather than read a provider.
var diContainerSetup = map[string]struct{}{
	"wire": {}, "unwire": {}, "init_resources": {}, "shutdown_resources": {},
	"override": {}, "override_providers": {}, "reset_singletons": {}, "config": {},
}

// judgePyContainerUse gives an edge from a Python importer into a container
// its case, as decision point 05 sets out. An edge into a dependency-injector
// container class is judged by judgeDIContainerUse. Otherwise, for a module
// singleton, a call to init or create_container, building AppContainer(), or
// container.register makes it a root. Otherwise a read such as
// container.db, or a call to an accessor such as get_container, makes it a
// locator. Otherwise an edge whose names are all type uses, including every
// name imported under if TYPE_CHECKING:, is a parameter.
func judgePyContainerUse(use sourceindex.ImportUse, tgt sourceindex.PackageEvidence) containerJudgement {
	if j, ok := judgeDIContainerUse(use, tgt.ContainerClasses); ok {
		return j
	}
	return judgeSingletonUse(use, tgt, pySingletonRules)
}

// judgeDIContainerUse judges an edge that uses a dependency-injector
// container class, and reports false when the edge uses none. Wiring,
// overriding or starting the container, such as container.wire(...), or
// building it with nothing read, such as Container(), makes it a root. A
// provider called on the container, such as Container.db(), makes it a
// locator. A use only as a type, including a Provide[Container.db] marker,
// makes it a parameter, with the providers the marker names as its fields.
func judgeDIContainerUse(use sourceindex.ImportUse, classes []string) (containerJudgement, bool) {
	containers := nameSet(classes)
	types := nameSet(use.Types)
	found, built := false, false
	var reads []string
	for _, name := range use.Names {
		if !hasName(containers, name) {
			continue
		}
		found = true
		if hasName(types, name) {
			continue
		}
		members := use.Fields[name]
		if len(members) == 0 {
			built = true
		}
		for _, m := range members {
			if hasName(diContainerSetup, m) {
				return containerJudgement{Case: CaseRoot}, true
			}
			reads = append(reads, name+"."+m)
		}
	}
	switch {
	case !found:
		return containerJudgement{}, false
	case len(reads) > 0:
		sort.Strings(reads)
		return containerJudgement{Case: CaseLocator, Accessors: reads}, true
	case built:
		return containerJudgement{Case: CaseRoot}, true
	}
	return containerJudgement{Case: CaseParameter, Fields: fieldsReadThrough(use, use.Types)}, true
}
