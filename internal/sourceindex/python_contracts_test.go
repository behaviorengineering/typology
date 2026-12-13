package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuildPython_generatedContractsAndTestSupport(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_contracts")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	wantContracts := map[string][]string{
		"orchard/rpc":  {"grpcio-tools", "protoc"},
		"orchard/rest": {"openapi-generator"},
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
	if ev := idx.Packages["orchard/fakes"]; ev.GeneratedContract {
		t.Fatalf("orchard/fakes comes from a generator off the contract list, got generators %v", ev.ContractGenerators)
	}

	pickers := idx.Packages["orchard/pickers"]
	if want := []string{"orchard/pickers/__init__.py"}; !reflect.DeepEqual(pickers.Files, want) {
		t.Fatalf("orchard/pickers files %v, want %v: test_*.py and conftest.py are test files", pickers.Files, want)
	}
	if pickers.ImportsTestFramework {
		t.Fatal("orchard/pickers: only its test files import pytest")
	}
	if got := graph["orchard/pickers"]; !reflect.DeepEqual(got, []string{"orchard/rpc"}) {
		t.Fatalf("orchard/pickers imports %v, want [orchard/rpc]", got)
	}
	if !idx.Packages["orchard/testkit"].ImportsTestFramework {
		t.Fatal("orchard/testkit imports pytest from a production file")
	}

	roles := map[string]string{}
	for _, n := range sourceindex.BuildRoleTopology(idx, graph).Packages {
		roles[n.Path] = n.Role
	}
	for path, want := range map[string]string{
		"orchard/rpc":     sourceindex.RoleContract,
		"orchard/rest":    sourceindex.RoleContract,
		"orchard/testkit": sourceindex.RoleTestSupport,
	} {
		if roles[path] != want {
			t.Fatalf("%s role=%q, want %q", path, roles[path], want)
		}
	}
	for _, path := range []string{"orchard/pickers", "orchard/fakes", "orchard/server"} {
		if r := roles[path]; r == sourceindex.RoleTestSupport || r == sourceindex.RoleContract {
			t.Fatalf("%s role=%q, want an ordinary role", path, r)
		}
	}
}
