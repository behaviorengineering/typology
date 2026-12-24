package pyrepo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScriptModules(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"standard":  {"[project.scripts]\nb = \"shop.main:run\"\na = \"shop.admin\"\nc = \"shop.main:other\"\n", []string{"shop.admin", "shop.main"}},
		"gui":       {"[project.gui-scripts]\na = \"shop.window:run\"\n", []string{"shop.window"}},
		"poetry":    {"[tool.poetry.scripts]\na = \"shop.cli:run\"\nb = { reference = \"run.sh\", type = \"file\" }\n", []string{"shop.cli"}},
		"none":      {"[project]\nname = \"shop\"\n", nil},
		"malformed": {"[project.scripts\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := ScriptModules(dir); !slices.Equal(got, tc.want) {
				t.Errorf("ScriptModules = %v, want %v", got, tc.want)
			}
		})
	}
	if got := ScriptModules(t.TempDir()); got != nil {
		t.Errorf("no file: %v", got)
	}
}
