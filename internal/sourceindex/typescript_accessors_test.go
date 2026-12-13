package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// The orchard runtime exports a container instance, a constant, a creator
// and an accessor that return a module-level variable, and an arrow function
// whose local shadows that variable.
func TestBuildTypeScript_moduleBindings(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "locator", "typescript", "orchard")
	idx, _, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	ev := idx.Packages["src/runtime"]
	if want := []string{"createContainer", "currentRuntime"}; !reflect.DeepEqual(ev.GlobalAccessors, want) {
		t.Errorf("GlobalAccessors = %v, want %v", ev.GlobalAccessors, want)
	}
	if want := []string{"RUNTIME_VERSION", "container"}; !reflect.DeepEqual(ev.ExportedVars, want) {
		t.Errorf("ExportedVars = %v, want %v", ev.ExportedVars, want)
	}
	if got := idx.Packages["src/pickers"].GlobalAccessors; got != nil {
		t.Errorf("pickers GlobalAccessors = %v, want none", got)
	}
}
