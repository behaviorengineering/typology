package sourceindex_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestReadNPMPackageName_scoped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"@theia/core"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := sourceindex.ReadNPMPackageName(dir)
	if err != nil {
		t.Fatal(err)
	}
	if name != "@theia/core" {
		t.Fatalf("name=%q", name)
	}
}

func TestReadNPMPackageName_missing(t *testing.T) {
	t.Parallel()
	name, err := sourceindex.ReadNPMPackageName(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if name != "" {
		t.Fatalf("name=%q", name)
	}
}

func TestReadNPMPackageNameUp_nearestAncestor(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nested := filepath.Join(root, "packages", "core", "src")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packages", "core", "package.json"), []byte(`{"name":"@theia/core"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := sourceindex.ReadNPMPackageNameUp(nested, root)
	if err != nil {
		t.Fatal(err)
	}
	if name != "@theia/core" {
		t.Fatalf("name=%q", name)
	}
}

func TestNPMImportTop(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"express":                "express",
		"express/lib/router":     "express",
		"@theia/core":            "@theia/core",
		"@theia/core/lib/common": "@theia/core",
		"./local":                "",
		"":                       "",
	}
	for spec, want := range cases {
		if got := sourceindex.NPMImportTop(spec); got != want {
			t.Fatalf("NPMImportTop(%q)=%q want %q", spec, got, want)
		}
	}
}
