package sourceindex

import "strings"

// testFrameworkImports are the Go test frameworks whose import from a
// production file shows the package exists to support tests.
var testFrameworkImports = []string{
	"github.com/stretchr/testify",
	"github.com/onsi/ginkgo",
	"github.com/onsi/gomega",
	"github.com/golang/mock/gomock",
	"go.uber.org/mock/gomock",
}

func isTestFrameworkImport(path string) bool {
	if path == "testing" {
		return true
	}
	for _, prefix := range testFrameworkImports {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// markTestSupport relabels packages that only test code uses. A package is
// test support when every first-party importer is test support, and either
// a production file imports a test framework, or nothing imports it and it
// imports a test-support package with that evidence. A production package
// that imports testing keeps its role, because production code imports it.
func markTestSupport(paths []string, nodes []RoleNode, byPath map[string]RoleNode, idx Index, importGraph map[string][]string) {
	keyOf := packageKeys(paths, idx)
	importers := make(map[string]map[string]struct{}, len(paths))
	imports := make(map[string][]string, len(paths))
	for _, p := range paths {
		for _, imp := range importGraph[p] {
			k, ok := keyOf[normalizePath(imp)]
			if !ok || k == p {
				continue
			}
			if importers[k] == nil {
				importers[k] = map[string]struct{}{}
			}
			importers[k][p] = struct{}{}
			imports[p] = append(imports[p], k)
		}
	}
	evidence := func(p string) bool { return idx.Packages[p].ImportsTestFramework }
	in := map[string]bool{}
	for i, p := range paths {
		if nodes[i].Role != RoleEntrypoint && (evidence(p) || len(importers[p]) == 0) {
			in[p] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for p := range in {
			if keepsTestSupport(p, in, importers[p], imports[p], evidence) {
				continue
			}
			delete(in, p)
			changed = true
		}
	}
	for i, p := range paths {
		if !in[p] {
			continue
		}
		reason := "imports_test_framework"
		if !evidence(p) {
			reason = "imports_test_support"
		}
		node := RoleNode{
			Path: nodes[i].Path, Role: RoleTestSupport, Confidence: confidenceStage1,
			Evidence: []string{reason, "test_only_importers"}, InspectedStage: 1,
			Language: nodes[i].Language,
		}
		nodes[i] = node
		indexRoleNode(byPath, p, idx.Packages[p], node)
	}
}

// keepsTestSupport reports whether p still qualifies given the current set.
func keepsTestSupport(p string, in map[string]bool, importers map[string]struct{}, imports []string, evidence func(string) bool) bool {
	for q := range importers {
		if !in[q] {
			return false
		}
	}
	if evidence(p) {
		return true
	}
	for _, k := range imports {
		if in[k] && evidence(k) {
			return true
		}
	}
	return false
}

// packageKeys maps each spelling of a package path to its index key.
func packageKeys(paths []string, idx Index) map[string]string {
	keys := make(map[string]string, 2*len(paths))
	for _, p := range paths {
		keys[p] = p
		if _, pathOnly := SplitPackageKey(p); pathOnly != "" {
			keys[pathOnly] = p
		}
		if evPath := normalizePath(idx.Packages[p].Path); evPath != "" {
			keys[evPath] = p
		}
	}
	return keys
}
