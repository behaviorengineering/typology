// Package gitignored tells the scanners which paths git ignores under a scan
// root, so a local clone or build output in an ignored folder stays out of the
// graph. Git is asked once per root and the answer is reused for the process.
package gitignored

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Set holds the paths git ignores under one root, relative to that root and
// in slash form. Folders git ignores as a whole are listed once, without the
// files inside them. The zero value ignores nothing.
type Set struct {
	roots []string // the root as given (absolute) and with symlinks resolved
	paths map[string]struct{}
}

var cache sync.Map // root -> *entry

type entry struct {
	once sync.Once
	set  Set
}

// For returns the ignored paths under root. When root is not inside a git
// work tree, or git is not installed, the set is empty and the scan runs as
// if nothing were ignored.
func For(root string) Set {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Set{}
	}
	resolved := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = r
	}
	v, _ := cache.LoadOrStore(abs, &entry{})
	e := v.(*entry)
	e.once.Do(func() {
		e.set = load(resolved)
		e.set.roots = uniqueRoots(abs, resolved)
	})
	return e.set
}

func uniqueRoots(abs, resolved string) []string {
	if abs == resolved {
		return []string{abs}
	}
	return []string{abs, resolved}
}

func load(root string) Set {
	// --directory lists a folder ignored as a whole once, so a large clone
	// costs one line. Paths print relative to cmd.Dir.
	git, err := exec.LookPath("git")
	if err != nil {
		// No git: nothing is known to be ignored.
		return Set{}
	}
	cmd := exec.Command(git, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z") //nolint:gosec // git comes from LookPath and the arguments are fixed.
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		// Not a git work tree: nothing is known to be ignored.
		return Set{}
	}
	return parse(out)
}

func parse(out []byte) Set {
	paths := map[string]struct{}{}
	for _, raw := range bytes.Split(out, []byte{0}) {
		p := strings.TrimSuffix(string(raw), "/")
		if p == "" || p == "." {
			continue
		}
		paths[p] = struct{}{}
	}
	return Set{paths: paths}
}

// Has reports whether git ignores path, or a folder that holds it. The path is
// absolute, or relative to the root the set was built for. The root itself is
// never ignored.
func (s Set) Has(path string) bool {
	if len(s.paths) == 0 {
		return false
	}
	rel, ok := s.rel(path)
	if !ok {
		return false
	}
	for {
		if _, ok := s.paths[rel]; ok {
			return true
		}
		i := strings.LastIndexByte(rel, '/')
		if i < 0 {
			return false
		}
		rel = rel[:i]
	}
}

// rel returns path relative to the set's root, in slash form. It is false for
// the root itself and for a path outside it.
func (s Set) rel(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return checkRel(path)
	}
	for _, root := range s.roots {
		r, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		if rel, ok := checkRel(r); ok {
			return rel, true
		}
	}
	return "", false
}

func checkRel(rel string) (string, bool) {
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}
