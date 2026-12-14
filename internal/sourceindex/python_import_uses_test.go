package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// The harbour fixture imports one runtime package by name, under
// TYPE_CHECKING, through plain and aliased module imports, relatively, and
// with a star import.
func TestBuildPython_importUses(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_import_uses")
	idx, _, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	const runtime = "harbour/runtime"
	want := map[string]map[string]sourceindex.ImportUse{
		// Members read on an imported instance, on a class-level annotated
		// field and on a self attribute copied from a parameter whose type
		// is a string annotation imported under TYPE_CHECKING.
		"harbour/docks": {runtime: {
			Names: []string{"Runtime", "Settings", "container"},
			Types: []string{"Runtime", "Settings"},
			Fields: map[string][]string{
				"Runtime":   {"clock"},
				"Settings":  {"name"},
				"container": {"db"},
			},
		}},
		// A plain import read as harbour.runtime.get_container, and an
		// aliased import of a module file of the runtime package.
		"harbour/cranes": {runtime: {Names: []string{"build", "get_container"}}},
		// A subpackage imported by name and a module file imported
		// relatively: their attributes are the names used.
		"harbour/quays": {runtime: {
			Names:  []string{"Runtime", "build"},
			Types:  []string{"Runtime"},
			Fields: map[string][]string{"Runtime": {"db"}},
		}},
		// A star import keeps its edge with an empty record.
		"harbour/app": {
			"harbour/docks": {Names: []string{"Dock"}},
			runtime:         {},
		},
	}
	for pkg, wantUses := range want {
		if got := idx.Packages[pkg].ImportUses; !reflect.DeepEqual(got, wantUses) {
			t.Errorf("%s ImportUses = %#v, want %#v", pkg, got, wantUses)
		}
	}
	if got := idx.Packages[runtime].ImportUses; got != nil {
		t.Errorf("%s ImportUses = %#v, want none", runtime, got)
	}
}
