package sourceindex_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func buildPythonFixture(t *testing.T, name string) (sourceindex.Index, map[string][]string) {
	t.Helper()
	idx, graph, err := sourceindex.BuildPython(filepath.Join("..", "..", "testdata", "locator", "python", name))
	if err != nil {
		t.Fatal(err)
	}
	return idx, graph
}

// The apiary packages reach the injector framework in each way the reader
// follows: a typed parameter of a plain import, a self attribute copied
// from a typed parameter, and a local built from the imported class.
func TestBuildPython_frameworkUses(t *testing.T) {
	t.Parallel()
	idx, graph := buildPythonFixture(t, "apiary")
	for path, want := range map[string]sourceindex.ImportUse{
		"apiary/smokers": {Names: []string{"Injector"}, Types: []string{"Injector"}, Fields: map[string][]string{"Injector": {"get"}}},
		"apiary/keepers": {Names: []string{"Injector", "inject"}, Types: []string{"Injector"}, Fields: map[string][]string{"Injector": {"get"}}},
		"apiary/app":     {Names: []string{"Injector"}, Fields: map[string][]string{"Injector": {"get"}}},
		"apiary/frames":  {Names: []string{"Injector"}, Types: []string{"Injector"}},
	} {
		got := idx.Packages[path].FrameworkUses[sourceindex.FrameworkInjector]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s uses %+v, want %+v", path, got, want)
		}
	}
	// apiary/frames imports no first-party package, so only its framework
	// use puts it in the graph.
	if _, ok := graph["apiary/frames"]; !ok {
		t.Errorf("graph has no apiary/frames entry: %v", graph)
	}
}

// Lagom registers with container[Cart] = cart and resolves with
// container[Sieve], which the reader records as __setitem__ and
// __getitem__.
func TestBuildPython_subscriptMembers(t *testing.T) {
	t.Parallel()
	idx, _ := buildPythonFixture(t, "quarry")
	for path, want := range map[string][]string{
		"quarry/carts":  {"__setitem__"},
		"quarry/sieves": {"__getitem__"},
	} {
		got := idx.Packages[path].FrameworkUses[sourceindex.FrameworkLagom].Fields["Container"]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s Container fields = %v, want %v", path, got, want)
		}
	}
}

// A dependency-injector container class makes a container package, and a
// Provide[Container.lamp] marker reads the container as a type, with the
// provider it names as its field.
func TestBuildPython_dependencyInjector(t *testing.T) {
	t.Parallel()
	idx, _ := buildPythonFixture(t, "lighthouse")
	if got := idx.Packages["lighthouse/containers"].ContainerClasses; !reflect.DeepEqual(got, []string{"Container"}) {
		t.Errorf("ContainerClasses = %v, want [Container]", got)
	}
	got := idx.Packages["lighthouse/keepers"].ImportUses["lighthouse/containers"]
	want := sourceindex.ImportUse{Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"lamp"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("keepers use of containers = %+v, want %+v", got, want)
	}
}

// Only a call to a class-like name makes a typed local, so members read on
// what a factory function returns don't count as members of the factory.
func TestBuildPython_factoryResultIsNotAnInstance(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":          "[project]\nname = \"mill\"\n",
		"mill/__init__.py":        "",
		"mill/stones/__init__.py": "class Stone:\n    pass\n\n\ndef make_stone():\n    return Stone()\n",
		"mill/wheels/__init__.py": "from mill.stones import Stone, make_stone\n\n" +
			"def turn():\n    a = Stone()\n    a.grind()\n    b = make_stone()\n    b.crack()\n",
	})
	got := idx.Packages["mill/wheels"].ImportUses["mill/stones"].Fields
	if want := map[string][]string{"Stone": {"grind"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Fields = %v, want %v", got, want)
	}
}

// Flask's own repo scans a flask package, so its imports of flask are
// first-party and make no framework use.
func TestBuildPython_firstPartyFrameworkName(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":            "[project]\nname = \"flask\"\n",
		"flask/__init__.py":         "",
		"flask/app/__init__.py":     "from flask.globals import current_app\n\n\ndef run():\n    return current_app.name\n",
		"flask/globals/__init__.py": "current_app = None\n",
	})
	if got := idx.Packages["flask/app"].FrameworkUses; got != nil {
		t.Errorf("FrameworkUses = %v, want none", got)
	}
}

// A module-level type alias such as Callable[[Injector], Cart] names
// Injector as a type, not a value.
func TestBuildPython_typeAliasIsATypeUse(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":    "[project]\nname = \"depot\"\n",
		"depot/__init__.py": "",
		"depot/carts/__init__.py": "from collections.abc import Callable\n\nfrom injector import Injector\n\n" +
			"CartFactory = Callable[[Injector], object]\n",
	})
	got := idx.Packages["depot/carts"].FrameworkUses[sourceindex.FrameworkInjector]
	if want := (sourceindex.ImportUse{Names: []string{"Injector"}, Types: []string{"Injector"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("injector use = %+v, want %+v", got, want)
	}
}

// buildPythonFiles writes files, keyed by path, into a new repo and indexes
// it.
func buildPythonFiles(t *testing.T, files map[string]string) sourceindex.Index {
	t.Helper()
	repo := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	idx, _, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}
