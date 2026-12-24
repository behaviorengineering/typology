package sourceindex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writePyTree(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	for name, body := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func TestBuildPython_sameNamePackagesStayApart(t *testing.T) {
	t.Parallel()
	const toml = "[project]\nname = \"x\"\n"
	repo := writePyTree(t, map[string]string{
		// Two projects, each with a regular package named shop.
		"sdk/pyproject.toml":              toml,
		"sdk/src/shop/__init__.py":        "",
		"sdk/src/shop/base.py":            "class Base: ...\n",
		"sdk/src/shop/benefit.py":         "class Grant: ...\n",
		"sdk/src/shop/v1/__init__.py":     "from shop.base import Base\nfrom shop.benefit import Grant\n",
		"server/pyproject.toml":           toml,
		"server/shop/__init__.py":         "",
		"server/shop/benefit/__init__.py": "class Benefit: ...\n",
		"server/shop/order/__init__.py":   "from shop.benefit import Benefit\n",
		// A project nested inside server's package imports the package around it.
		"server/shop/jobs/pyproject.toml":    toml,
		"server/shop/jobs/fetch/__init__.py": "from shop.benefit import Benefit\n",
		// A namespace package spread over two projects.
		"one/pyproject.toml":          toml,
		"one/src/parts/a/__init__.py": "from parts.b import B\n",
		"two/pyproject.toml":          toml,
		"two/src/parts/b/__init__.py": "class B: ...\n",
	})
	index, graph, err := BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]string{
		"sdk/src/shop/v1":        "sdk/src/shop",
		"server/shop/order":      "server/shop/benefit",
		"server/shop/jobs/fetch": "server/shop/benefit",
		"one/src/parts/a":        "two/src/parts/b",
	} {
		if got := graph[from]; !slices.Equal(got, []string{want}) {
			t.Errorf("%s imports %v, want only %s", from, got, want)
		}
		if _, ok := index.Packages[from].ImportUses[want]; !ok {
			t.Errorf("%s has no recorded use of %s", from, want)
		}
	}
}
