package assemblygraph_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

// The nursery package holds a dependency injector beside a main module, so it
// wins the entrypoint role and carries the container modifier. Its importers
// are judged by how they use the injector: a call to the accessor is a
// locator, building the injector is a root, and a plain helper import has no
// case.
func TestBuild_pythonEntrypointContainer(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	files := map[string]string{
		"pyproject.toml":      "[project]\nname = \"nursery\"\n",
		"nursery/__init__.py": "",
		"nursery/__main__.py": "from nursery.app import run\n\nrun()\n",
		"nursery/app.py":      "def run():\n    return 1\n",
		"nursery/paths.py":    "def data_path(name):\n    return name\n",
		"nursery/injector.py": nurseryInjector,
		"nursery/seeds/__init__.py": "from nursery.injector import get_global_injector\n\n\n" +
			"def sow():\n    return get_global_injector().get(\"seed\")\n",
		"nursery/greenhouse/__init__.py": "from nursery.injector import create_application_injector\n\n\n" +
			"def open_house():\n    return create_application_injector()\n",
		"nursery/labels/__init__.py": "from nursery.paths import data_path\n\n\n" +
			"def label():\n    return data_path(\"label\")\n",
	}
	for rel, body := range files {
		path := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: repo})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	pathByID := map[string]string{}
	for _, n := range g.Nodes {
		pathByID[n.ID] = n.Path
		if n.Path == "nursery" && n.Role != sourceindex.RoleEntrypoint {
			t.Errorf("nursery role = %s, want %s", n.Role, sourceindex.RoleEntrypoint)
		}
	}
	got := map[string]string{}
	for _, e := range g.Edges {
		if pathByID[e.Target] == "nursery" {
			got[pathByID[e.Source]] = e.ContainerCase
		}
	}
	want := map[string]string{"nursery/seeds": "locator", "nursery/greenhouse": "root", "nursery/labels": ""}
	for src, wantCase := range want {
		if gotCase, ok := got[src]; !ok || gotCase != wantCase {
			t.Errorf("%s -> nursery: case = %q (present %v), want %q", src, gotCase, ok, wantCase)
		}
	}
}

const nurseryInjector = `_bed: Injector | None = None


def create_application_injector() -> Injector:
    return Injector()


def get_injector(fresh: bool = False) -> Injector:
    global _bed
    if _bed is None:
        _bed = create_application_injector()
    return _bed


def get_global_injector(fresh: bool = False) -> Injector:
    return get_injector(fresh)
`
