package assemblygraph

import "github.com/behaviorengineering/typology/internal/sourceindex"

// pySingletonRules are Python's naming rules for module singletons.
var pySingletonRules = singletonRules{
	isLifecycle:   sourceindex.IsPythonContainerLifecycle,
	isContainer:   sourceindex.IsPythonContainerName,
	isRegistering: isSingletonRegistration,
}

// judgePyContainerUse gives an edge from a Python importer into a module
// singleton its case, as decision point 05 sets out. A call to init or
// create_container, building AppContainer(), or container.register makes it
// a root. Otherwise a read such as container.db, or a call to an accessor
// such as get_container, makes it a locator. Otherwise an edge whose names
// are all type uses, including every name imported under if TYPE_CHECKING:,
// is a parameter.
func judgePyContainerUse(use sourceindex.ImportUse, tgt sourceindex.PackageEvidence) containerJudgement {
	return judgeSingletonUse(use, tgt, pySingletonRules)
}
