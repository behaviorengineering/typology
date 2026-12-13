package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuildTypeScript_importUses(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "typescript_import_uses")
	idx, _, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	const runtime = "src/runtime"
	want := map[string]map[string]sourceindex.ImportUse{
		// Members read on an imported instance, and on parameters typed with
		// type-only imports from two files of one package.
		"src/beds": {runtime: {
			Names: []string{"Clock", "Settings", "container"},
			Types: []string{"Clock", "Settings"},
			Fields: map[string][]string{
				"Clock":     {"now"},
				"Settings":  {"name"},
				"container": {"db", "get"},
			},
		}},
		// Plain names used only as types, typeof in a type, an enum member
		// and a namespace member in a type, and fields read through
		// this.runtime and r.
		"src/sprinklers": {runtime: {
			Names:  []string{"Runtime", "Season", "container"},
			Types:  []string{"Runtime", "Season", "container"},
			Fields: map[string][]string{"Runtime": {"clock", "db"}},
		}},
		// A default import, a name used as both type and value, namespace
		// members called, and a side-effect import that brings in nothing.
		"src/main": {
			runtime: {
				Names:  []string{"Runtime", "boot", "container", "default"},
				Fields: map[string][]string{"container": {"get"}},
			},
			"src/sprinklers": {},
		},
		// Re-exports, one of them type-only.
		"src/catalog": {runtime: {
			Names: []string{"Runtime", "Settings"},
			Types: []string{"Settings"},
		}},
	}
	for pkg, wantUses := range want {
		got := idx.Packages[pkg].ImportUses
		if !reflect.DeepEqual(got, wantUses) {
			t.Errorf("%s ImportUses = %#v, want %#v", pkg, got, wantUses)
		}
	}
	// The runtime package's index re-exports its own files, which is no use
	// of another package.
	if got := idx.Packages[runtime].ImportUses; got != nil {
		t.Errorf("%s ImportUses = %#v, want none", runtime, got)
	}
}
