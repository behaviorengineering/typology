package sourceindex_test

import (
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestIsPythonContainerName_injector(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"injector": true, "_global_injector": true, "Injector": true, "injectors": false,
	} {
		if got := sourceindex.IsPythonContainerName(name); got != want {
			t.Errorf("IsPythonContainerName(%q) = %v, want %v", name, got, want)
		}
	}
}

const orchardTrellis = `_hive: Container | None = None


def create_container() -> Container:
    return Container()


def get_container(fresh: bool = False) -> Container:
    global _hive
    if _hive is None:
        _hive = create_container()
    return _hive


def get_active_container() -> Container:
    global _hive
    active = _hive
    return active


def get_shared_container(fresh: bool = False) -> Container:
    return get_container(fresh)


def get_loose_container(fresh: bool = False) -> Container:
    return Container()


def reset_crate(fresh: bool = False) -> Crate:
    global _hive
    _hive = None
    return Crate()
`

// A function annotated with a container type is an accessor when it declares
// a module-level binding global, or returns a call to another accessor. A
// function that only builds a container, or whose annotation is no container
// type, is not.
func TestBuildPython_accessorReturningAccessor(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":      "[project]\nname = \"orchard\"\n",
		"orchard/__init__.py": "",
		"orchard/trellis.py":  orchardTrellis,
	})
	ev, ok := idx.Packages["orchard"]
	if !ok {
		t.Fatalf("no orchard package in %v", idx.Packages)
	}
	want := []string{"get_active_container", "get_container", "get_shared_container"}
	if !reflect.DeepEqual(ev.GlobalAccessors, want) {
		t.Errorf("GlobalAccessors = %v, want %v", ev.GlobalAccessors, want)
	}
}
