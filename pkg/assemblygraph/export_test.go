package assemblygraph

import "github.com/behaviorengineering/typology/internal/sourceindex"

// JudgePyFrameworkUseForTest returns the case judgePyFrameworkUse gives an
// edge into a Python framework node.
func JudgePyFrameworkUseForTest(framework string, use sourceindex.ImportUse) string {
	return judgePyFrameworkUse(framework, use).Case
}
