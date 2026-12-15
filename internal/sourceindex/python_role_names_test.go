package sourceindex_test

import "testing"

// A module-level load function marks a config package, and a load method on
// a model class does not.
func TestBuildPython_configLoaders(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":   "[project]\nname = \"mill\"\n",
		"mill/__init__.py": "",
		"mill/settings.py": "def load_config(path):\n    return {}\n",
		"mill/grain/__init__.py": "class Sack:\n    def load(self, path):\n        return self\n\n" +
			"    def load_state(self, state):\n        return self\n",
		"mill/press/__init__.py": "def load(path):\n    return {}\n",
	})
	for pkg, want := range map[string]bool{"mill": true, "mill/grain": false, "mill/press": true} {
		ev, ok := idx.Packages[pkg]
		if !ok {
			t.Fatalf("package %s not indexed", pkg)
		}
		if got := ev.ConfigSurface; got != want {
			t.Errorf("%s ConfigSurface = %v, want %v", pkg, got, want)
		}
	}
}

// A module-level find function marks a locator package, and a find method on
// a query class does not.
func TestBuildPython_locatorNames(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":   "[project]\nname = \"mill\"\n",
		"mill/__init__.py": "def find_root(start):\n    return start\n",
		"mill/ledger/__init__.py": "class Ledger:\n    async def find(self, key):\n        return None\n\n" +
			"    def normalize_name(self, value):\n        return value\n",
	})
	for pkg, want := range map[string]bool{"mill": true, "mill/ledger": false} {
		ev, ok := idx.Packages[pkg]
		if !ok {
			t.Fatalf("package %s not indexed", pkg)
		}
		if got := ev.LocatorSurface; got != want {
			t.Errorf("%s LocatorSurface = %v, want %v", pkg, got, want)
		}
	}
}
