// Package gitignoredtest builds throwaway git work trees for tests that check
// which folders the scanners skip.
package gitignoredtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Repo creates a git work tree in a temp folder, writes files into it and
// returns its root. Keys are paths relative to the root in slash form, such as
// ".gitignore" or "tmp/clone/package.json". It skips the test when git is not
// installed.
func Repo(t testing.TB, files map[string]string) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	cmd := exec.Command(git, "init", "-q") //nolint:gosec // git comes from LookPath and the arguments are fixed.
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
