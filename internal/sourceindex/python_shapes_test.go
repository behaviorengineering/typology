package sourceindex_test

import (
	"reflect"
	"testing"
)

// Module-level values are ValueDecls, and type aliases are not.
func TestBuildPython_valueDecls(t *testing.T) {
	t.Parallel()
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":    "[project]\nname = \"depot\"\n",
		"depot/__init__.py": "",
		"depot/kinds/__init__.py": "import logging\nfrom typing import Callable, Literal, NewType, TypeAlias\n\n" +
			"class Crate:\n    pass\n\n" +
			"Loader = Callable[[int], Crate]\nKind = Literal[\"a\", \"b\"]\nEither = Crate | None\n" +
			"CrateId = NewType(\"CrateId\", int)\nAlias: TypeAlias = int\n" +
			"logger = logging.getLogger(__name__)\nMAX_CRATES = 3\nCACHE: dict[str, int] = {}\n",
	})
	want := []string{"CACHE", "MAX_CRATES", "logger"}
	if got := idx.Packages["depot/kinds"].ValueDecls; !reflect.DeepEqual(got, want) {
		t.Errorf("ValueDecls = %v, want %v", got, want)
	}
}
