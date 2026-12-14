package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestIsPythonContainerName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"container": true, "_runtime": true, "app_container": true, "AppRuntime": true,
		"APP_CONTAINER": true, "containers": false, "runner": false, "Store": false,
	} {
		if got := sourceindex.IsPythonContainerName(name); got != want {
			t.Errorf("IsPythonContainerName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestIsPythonContainerLifecycle(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"init": true, "set_default": true, "create_container": true, "init_runtime": true,
		"build_app_runtime": true, "create_logger": false, "create": false, "get_container": false,
	} {
		if got := sourceindex.IsPythonContainerLifecycle(name); got != want {
			t.Errorf("IsPythonContainerLifecycle(%q) = %v, want %v", name, got, want)
		}
	}
}

// The greenhouse runtime binds container at module level and keeps
// _current behind create_container and current_runtime. A function that
// assigns its own _current without a global statement returns a local, so
// passthrough is no accessor. The locator fixture test checks the role.
func TestBuildPython_moduleSingleton(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "locator", "python", "greenhouse")
	idx, _, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := idx.Packages["greenhouse/runtime"]
	if !ok {
		t.Fatalf("no runtime package in %v", idx.Packages)
	}
	if want := []string{"RUNTIME_VERSION", "container"}; !reflect.DeepEqual(ev.ExportedVars, want) {
		t.Errorf("ExportedVars = %v, want %v", ev.ExportedVars, want)
	}
	if want := []string{"create_container", "current_runtime"}; !reflect.DeepEqual(ev.GlobalAccessors, want) {
		t.Errorf("GlobalAccessors = %v, want %v", ev.GlobalAccessors, want)
	}
}
