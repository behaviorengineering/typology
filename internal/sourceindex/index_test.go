package sourceindex_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/gorepo"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuild_indexesFixturePackages(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "tiny-module")
	idx, err := sourceindex.Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	pkg, ok := idx.Package("internal/billing/httpapi")
	if !ok {
		t.Fatalf("expected package evidence for httpapi, got %+v", idx.Packages)
	}
	if pkg.Name != "httpapi" {
		t.Fatalf("package name = %q, want httpapi", pkg.Name)
	}
	if !pkg.HasStaticAnchor() {
		t.Fatalf("expected static anchor in %+v", pkg)
	}
	found := false
	for _, fn := range pkg.ExportedFuncs {
		if fn == "Handle" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected Handle exported func, got %+v", pkg.ExportedFuncs)
	}
}

func TestBuild_indexesWorkspaceRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "go.work"), "go 1.26.5\n\nuse (\n\t./engine\n\t./lib\n)\n")
	mustWrite(t, filepath.Join(root, "engine", "go.mod"), "module example.com/ws/engine\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "engine", "cmd", "app", "main.go"), "package main\n\nfunc main() {}\n")
	mustWrite(t, filepath.Join(root, "lib", "go.mod"), "module example.com/ws/lib\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "lib", "widget", "widget.go"), "package widget\n\nfunc New() {}\n")

	modules, err := gorepo.ResolveModules(root, []string{"engine", "lib"}, "")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := sourceindex.BuildInModules(root, modules)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.Package("engine/cmd/app"); !ok {
		t.Fatalf("expected engine/cmd/app, got %+v", idx.Packages)
	}
	if _, ok := idx.Package("lib/widget"); !ok {
		t.Fatalf("expected lib/widget, got %+v", idx.Packages)
	}
}

func TestBuild_workspaceRequiresScope(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "go.work"), "go 1.26.5\n\nuse (\n\t./engine\n\t./lib\n)\n")
	mustWrite(t, filepath.Join(root, "engine", "go.mod"), "module example.com/ws/engine\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "engine", "svc", "svc.go"), "package svc\n")
	mustWrite(t, filepath.Join(root, "lib", "go.mod"), "module example.com/ws/lib\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "lib", "widget", "widget.go"), "package widget\n")

	if _, err := sourceindex.Build(root); err == nil {
		t.Fatal("expected an unscoped multi-module workspace to fail")
	}
}

func TestBuildInModules_excludesSibling(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "go.work"), "go 1.26.5\n\nuse (\n\t./engine\n\t./lib\n)\n")
	mustWrite(t, filepath.Join(root, "engine", "go.mod"), "module example.com/ws/engine\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "engine", "svc", "svc.go"), "package svc\n")
	mustWrite(t, filepath.Join(root, "lib", "go.mod"), "module example.com/ws/lib\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(root, "lib", "widget", "widget.go"), "package widget\n")

	modules, err := gorepo.ResolveModules(root, []string{"engine"}, "")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := sourceindex.BuildInModules(root, modules)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.Package("lib/widget"); ok {
		t.Fatalf("out-of-scope package appeared in source index: %+v", idx.Packages)
	}
	if _, ok := idx.Package("engine/svc"); !ok {
		t.Fatalf("in-scope package missing from source index: %+v", idx.Packages)
	}
}

func TestBuild_marksUnanchoredPackage(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/sourceindex\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(repo, "internal", "empty", "empty.go"), "package empty\n\nfunc hidden() {}\n")

	idx, err := sourceindex.Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	pkg, ok := idx.Package("internal/empty")
	if !ok {
		t.Fatalf("expected package evidence for internal/empty, got %+v", idx.Packages)
	}
	if pkg.HasStaticAnchor() {
		t.Fatalf("expected unanchored package, got %+v", pkg)
	}
	if strings.Contains(strings.Join(pkg.ExportedFuncs, ","), "hidden") {
		t.Fatalf("unexported helper should not be treated as anchor: %+v", pkg)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Only calls on the os and io/ioutil packages are file writes. A method that
// shares a name, such as a buffer's Write or a record's Create, is not.
func TestBuild_fileWriteNeedsOSPackage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"os_write_file", "package p\n\nimport \"os\"\n\nfunc Save() error { return os.WriteFile(\"a\", nil, 0o644) }\n", true},
		{"os_mkdir_all", "package p\n\nimport \"os\"\n\nfunc Prep() error { return os.MkdirAll(\"a\", 0o755) }\n", true},
		{"os_create", "package p\n\nimport \"os\"\n\nfunc Open() { _, _ = os.Create(\"a\") }\n", true},
		{"ioutil_write_file", "package p\n\nimport \"io/ioutil\"\n\nfunc Save() error { return ioutil.WriteFile(\"a\", nil, 0o644) }\n", true},
		{"aliased_os", "package p\n\nimport fsys \"os\"\n\nfunc Save() error { return fsys.WriteFile(\"a\", nil, 0o644) }\n", true},
		{"buffer_write", "package p\n\nimport \"bytes\"\n\nfunc Fill() { var b bytes.Buffer; _, _ = b.Write(nil) }\n", false},
		{"record_create", "package p\n\ntype Store struct{}\n\nfunc (Store) Create() {}\n\nfunc Add(s Store) { s.Create() }\n", false},
		{"other_package_write_file", "package p\n\nimport \"example.com/other\"\n\nfunc Save() { other.WriteFile() }\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/fw\n\ngo 1.26.5\n")
			mustWrite(t, filepath.Join(repo, "internal", "p", "p.go"), tc.src)
			idx, err := sourceindex.Build(repo)
			if err != nil {
				t.Fatal(err)
			}
			pkg, ok := idx.Package("internal/p")
			if !ok {
				t.Fatalf("no evidence for internal/p: %+v", idx.Packages)
			}
			if pkg.ExportFileWrite != tc.want {
				t.Fatalf("ExportFileWrite = %v, want %v", pkg.ExportFileWrite, tc.want)
			}
		})
	}
}

func TestBuild_scansFilesAnotherPlatformBuilds(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "go_platform")
	idx, err := sourceindex.Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	pkg, ok := idx.Package("pump")
	if !ok {
		t.Fatalf("expected pump evidence, got %+v", idx.Packages)
	}
	wantFuncs := []string{"Drain", "Flush", "Prime", "Start"}
	if !reflect.DeepEqual(pkg.ExportedFuncs, wantFuncs) {
		t.Fatalf("exported funcs = %v, want %v (Wire and main need a custom tag)", pkg.ExportedFuncs, wantFuncs)
	}
	wantFiles := []string{"pump/flush.go", "pump/legacy.go", "pump/pump.go", "pump/pump_plan9.go"}
	if !reflect.DeepEqual(pkg.Files, wantFiles) {
		t.Fatalf("files = %v, want %v", pkg.Files, wantFiles)
	}
}

// Exported vars and consts are ValueDecls; types are not.
func TestBuild_valueDecls(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/sourceindex\n\ngo 1.26.5\n")
	mustWrite(t, filepath.Join(repo, "internal", "vault", "vault.go"),
		"package vault\n\nconst DefaultPort = 8200\n\nvar Timeout = 3\n\ntype Secret struct{}\n")
	idx, err := sourceindex.Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	pkg, ok := idx.Package("internal/vault")
	if !ok {
		t.Fatalf("no internal/vault in %+v", idx.Packages)
	}
	if want := []string{"DefaultPort", "Timeout"}; strings.Join(pkg.ValueDecls, ",") != strings.Join(want, ",") {
		t.Errorf("ValueDecls = %v, want %v", pkg.ValueDecls, want)
	}
}
