package tsrepo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/internal/tsrepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

func TestFindRoots_markersAndSkips(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "package.json"), `{"name":"root"}`+"\n")
	mustWrite(t, filepath.Join(root, "apps", "web", "tsconfig.json"), "{}\n")
	mustWrite(t, filepath.Join(root, "legacy", "package.json"), `{"name":"legacy"}`+"\n")
	mustWrite(t, filepath.Join(root, "node_modules", "pkg", "package.json"), `{"name":"skip-me"}`+"\n")
	mustWrite(t, filepath.Join(root, "dist", "package.json"), `{"name":"built"}`+"\n")
	mustWrite(t, filepath.Join(root, ".git", "hooks", "package.json"), `{"name":"git"}`+"\n")
	mustWrite(t, filepath.Join(root, "testdata", "fixture", "package.json"), `{"name":"fixture"}`+"\n")

	roots, err := tsrepo.FindRoots(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]struct{}{}
	for _, r := range roots {
		got[r.Rel] = struct{}{}
	}
	for _, want := range []string{".", "apps/web", "legacy"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing root %q in %+v", want, roots)
		}
	}
	for _, skip := range []string{"node_modules/pkg", "dist", ".git/hooks", "testdata/fixture"} {
		if _, ok := got[skip]; ok {
			t.Fatalf("unexpected skipped root %q in %+v", skip, roots)
		}
	}
	for i := 1; i < len(roots); i++ {
		if roots[i-1].Rel > roots[i].Rel {
			t.Fatalf("roots not sorted by rel: %+v", roots)
		}
	}
}

func TestFindRoots_emptyRoot(t *testing.T) {
	t.Parallel()
	_, err := tsrepo.FindRoots("")
	if err == nil {
		t.Fatal("expected error")
	}
	code, ok := terrors.CodeOf(err)
	if !ok || code != terrors.CodeInvalid {
		t.Fatalf("code=%v ok=%v err=%v", code, ok, err)
	}
}

func TestFindRootsContext_nilContext(t *testing.T) {
	t.Parallel()
	_, err := tsrepo.FindRootsContext(nil, t.TempDir()) //nolint:staticcheck // nil is the case under test.
	if err == nil {
		t.Fatal("expected error")
	}
	code, ok := terrors.CodeOf(err)
	if !ok || code != terrors.CodeInvalid {
		t.Fatalf("code=%v ok=%v err=%v", code, ok, err)
	}
}

func TestOutermostRoots_dropsNested(t *testing.T) {
	t.Parallel()
	roots := []tsrepo.Root{
		{Rel: "apps/web", Dir: "/tmp/apps/web"},
		{Rel: "apps/web/pkg", Dir: "/tmp/apps/web/pkg"},
		{Rel: "tools", Dir: "/tmp/tools"},
	}
	got := tsrepo.OutermostRoots(roots)
	rels := map[string]struct{}{}
	for _, r := range got {
		rels[r.Rel] = struct{}{}
	}
	if _, ok := rels["apps/web/pkg"]; ok {
		t.Fatalf("nested root kept: %+v", got)
	}
	if _, ok := rels["apps/web"]; !ok {
		t.Fatalf("parent dropped: %+v", got)
	}
}

func TestHasTypeScriptRoot(t *testing.T) {
	t.Parallel()
	tiny, err := filepath.Abs(filepath.Join("..", "..", "testdata", "typescript_tiny"))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := tsrepo.HasTypeScriptRoot(tiny)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected typescript_tiny to have a TypeScript root")
	}
	empty := t.TempDir()
	ok, err = tsrepo.HasTypeScriptRoot(empty)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("empty dir should not report a TypeScript root")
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

func TestFindRoots_skipsGitIgnored(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	mustWrite(t, filepath.Join(root, ".gitignore"), "tmp/\n")
	mustWrite(t, filepath.Join(root, "app", "package.json"), `{"name":"x"}`+"\n")
	mustWrite(t, filepath.Join(root, "tmp", "clone", "package.json"), `{"name":"x"}`+"\n")

	roots, err := tsrepo.FindRoots(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]struct{}{}
	for _, r := range roots {
		got[r.Rel] = struct{}{}
	}
	if _, ok := got["app"]; !ok {
		t.Fatalf("missing root app in %+v", roots)
	}
	if _, ok := got["tmp/clone"]; ok {
		t.Fatalf("root in a git-ignored folder was found: %+v", roots)
	}
}
