package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuildTypeScript_generatedContracts(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "typescript_contracts")
	idx, graph, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	wantContracts := map[string][]string{
		"src/graphql/generated": {"graphql-codegen"},
		"src/rest/generated":    {"openapi-typescript"},
		"src/proto":             {"protoc-gen-es"},
	}
	for path, generators := range wantContracts {
		ev, ok := idx.Packages[path]
		if !ok {
			t.Fatalf("missing package %s in %v", path, keysOf(idx.Packages))
		}
		if !ev.GeneratedContract || !reflect.DeepEqual(ev.ContractGenerators, generators) {
			t.Fatalf("%s contract=%t generators=%v, want true %v", path, ev.GeneratedContract, ev.ContractGenerators, generators)
		}
	}
	if _, ok := idx.Packages["src/mocks/generated"]; ok {
		t.Fatal("src/mocks/generated has no contract marker and must stay skipped")
	}
	if ev := idx.Packages["src/pages"]; ev.GeneratedContract || ev.SkippedFolderImports != 1 {
		t.Fatalf("src/pages contract=%t skippedFolderImports=%d, want false 1", ev.GeneratedContract, ev.SkippedFolderImports)
	}
	if got := graph["src/pages"]; !reflect.DeepEqual(got, []string{"src/graphql/generated"}) {
		t.Fatalf("src/pages imports %v, want [src/graphql/generated]", got)
	}
	if got := graph["src/server"]; !reflect.DeepEqual(got, []string{"src/proto", "src/rest/generated"}) {
		t.Fatalf("src/server imports %v, want [src/proto src/rest/generated]", got)
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	for path := range wantContracts {
		if n, ok := topo.Package(path); !ok || n.Role != sourceindex.RoleContract {
			t.Fatalf("%s role=%q, want contract", path, n.Role)
		}
	}
}

func keysOf(m map[string]sourceindex.PackageEvidence) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
