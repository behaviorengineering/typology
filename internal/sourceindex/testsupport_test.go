package sourceindex_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// A test harness imports a test framework and only test code imports it, so
// it is test support. A production package that imports testing keeps its
// role because production code imports it.
func TestBuildRoleTopology_testSupport(t *testing.T) {
	t.Parallel()
	idx := sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
		"cmd/app":         {Path: "cmd/app", Name: "main", HasMain: true},
		"internal/server": {Path: "internal/server", Name: "server", ImportsNetHTTP: true, HTTPListenServe: true, ExportedFuncs: []string{"Serve"}},
		"internal/core":   {Path: "internal/core", Name: "core", ImportsTestFramework: true, ExportedFuncs: []string{"Run"}},
		"tests/harness":   {Path: "tests/harness", Name: "harness", ImportsTestFramework: true, ExportedFuncs: []string{"StartCluster"}},
		"tests/suite":     {Path: "tests/suite", Name: "suite", ExportedFuncs: []string{"Base"}},
		"tests/helpers":   {Path: "tests/helpers", Name: "helpers", ImportsTestFramework: true, ExportedFuncs: []string{"Eventually"}},
		"internal/unused": {Path: "internal/unused", Name: "unused", ExportedFuncs: []string{"Later"}},
		"internal/leaky":  {Path: "internal/leaky", Name: "leaky", ExportedFuncs: []string{"Use"}},
	}}
	graph := map[string][]string{
		"cmd/app":         {"internal/server", "internal/core", "internal/leaky"},
		"internal/server": {},
		"internal/core":   {},
		"tests/harness":   {"internal/server", "tests/helpers"},
		"tests/suite":     {"tests/harness"},
		"tests/helpers":   {},
		"internal/unused": {"internal/server"},
		"internal/leaky":  {"tests/helpers"},
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	want := map[string]bool{
		"tests/harness":   true,  // framework import, only test support imports it
		"tests/suite":     true,  // nothing imports it, imports the harness
		"internal/core":   false, // imports testing, but the entrypoint imports it
		"tests/helpers":   false, // production package internal/leaky imports it
		"internal/unused": false, // nothing imports it, but it has no test evidence
		"cmd/app":         false,
	}
	for path, wantTS := range want {
		n := roleOf(t, topo, path)
		if (n.Role == sourceindex.RoleTestSupport) != wantTS {
			t.Errorf("%s role=%q evidence=%v, want test_support=%v", path, n.Role, n.Evidence, wantTS)
		}
	}
}
