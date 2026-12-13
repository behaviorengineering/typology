package gorepo_test

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/behaviorengineering/typology/internal/gorepo"
)

func TestPlatformVariants_keepsOnlyFilesAnotherPlatformBuilds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := map[string]string{
		"a_windows.go":      "package kitchen\n",
		"b.go":              "//go:build linux && cgo\n\npackage kitchen\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
		"c.go":              "//go:build wireinject\n\npackage kitchen\n",
		"d.go":              "//go:build ignore\n\npackage main\n",
		"e.go":              "//go:build linux && wireinject\n\npackage kitchen\n",
		"f.go":              "//go:build windows || wireinject\n\npackage kitchen\n",
		"g.go":              "// +build plan9\n\npackage kitchen\n",
		"h_linux.go":        "//go:build windows\n\npackage kitchen\n",
		"i_darwin.go":       "//go:build ios\n\npackage kitchen\n",
		"j_windows_test.go": "package kitchen\n",
		"k.go":              "//go:build windows\n\npackage\n",
		"l.go":              "//go:build go1.99 && windows\n\npackage kitchen\n",
		"m.go":              "//go:build windows\n// +build wireinject\n\npackage kitchen\n",
	}
	names := make([]string, 0, len(files))
	for name, src := range files {
		mustWrite(t, filepath.Join(dir, name), src)
		names = append(names, name)
	}
	sort.Strings(names)
	got, err := gorepo.PlatformVariants(dir, names)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	imports := map[string][]string{}
	for _, f := range got {
		kept = append(kept, f.Name)
		imports[f.Name] = f.Imports
	}
	want := []string{"a_windows.go", "b.go", "f.go", "g.go", "i_darwin.go", "l.go", "m.go"}
	if !reflect.DeepEqual(kept, want) {
		t.Fatalf("kept = %v, want %v", kept, want)
	}
	if !reflect.DeepEqual(imports["b.go"], []string{"os/exec"}) {
		t.Fatalf("b.go imports = %v, want [os/exec]", imports["b.go"])
	}
}
