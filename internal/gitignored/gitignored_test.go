package gitignored

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHas_foldersFilesAndRoot(t *testing.T) {
	t.Parallel()
	s := parse([]byte("tmp/\x00build/out.js\x00\x00"))
	s.roots = []string{"/repo"}

	cases := []struct {
		path string
		want bool
	}{
		{"/repo/tmp", true},
		{"/repo/tmp/clone/src", true},
		{"/repo/build/out.js", true},
		{"/repo/build", false},
		{"/repo/tmpfile", false},
		{"/repo", false},
		{"/elsewhere/tmp", false},
		{"tmp/clone", true},
		{"src", false},
	}
	for _, c := range cases {
		if got := s.Has(c.path); got != c.want {
			t.Errorf("Has(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestHas_zeroValueIgnoresNothing(t *testing.T) {
	t.Parallel()
	var s Set
	if s.Has("/repo/tmp") {
		t.Fatal("zero Set reported a path as ignored")
	}
}

func TestFor_readsGitIgnore(t *testing.T) {
	t.Parallel()
	root := initRepo(t)
	mustWrite(t, filepath.Join(root, ".gitignore"), "tmp/\n*.log\n")
	mustWrite(t, filepath.Join(root, "tmp", "clone", "package.json"), "{}\n")
	mustWrite(t, filepath.Join(root, "src", "app.ts"), "export {}\n")
	mustWrite(t, filepath.Join(root, "src", "debug.log"), "x\n")

	s := For(root)
	if !s.Has(filepath.Join(root, "tmp", "clone")) {
		t.Error("tmp/clone should be ignored")
	}
	if !s.Has(filepath.Join(root, "src", "debug.log")) {
		t.Error("src/debug.log should be ignored")
	}
	if s.Has(filepath.Join(root, "src")) || s.Has(filepath.Join(root, "src", "app.ts")) {
		t.Error("src should not be ignored")
	}
}

func TestFor_ignoredScanRootIsNotIgnored(t *testing.T) {
	t.Parallel()
	root := initRepo(t)
	mustWrite(t, filepath.Join(root, ".gitignore"), "tmp/\n")
	mustWrite(t, filepath.Join(root, "tmp", "clone", "src", "app.ts"), "export {}\n")

	scan := filepath.Join(root, "tmp", "clone")
	s := For(scan)
	if s.Has(filepath.Join(scan, "src")) {
		t.Error("a scan rooted inside an ignored folder must still see its own files")
	}
}

func TestFor_outsideGitIgnoresNothing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, ".gitignore"), "tmp/\n")
	mustWrite(t, filepath.Join(root, "tmp", "a.ts"), "export {}\n")
	if For(root).Has(filepath.Join(root, "tmp")) {
		t.Error("outside a git work tree nothing is ignored")
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	return root
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
