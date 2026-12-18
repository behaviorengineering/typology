// Package tsrepo discovers TypeScript project roots for typology harvest.
package tsrepo

import (
	"context"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/gitignored"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// Root is one TypeScript project root under a repository.
type Root struct {
	// Dir is the absolute path to the project root (directory containing
	// package.json or tsconfig.json).
	Dir string
	// Rel is the repo-relative slash path ("." for repo root).
	Rel string
}

// FindRoots walks repoRoot for TypeScript project markers.
// Markers: package.json, tsconfig.json. Nested .git / node_modules / dist skipped.
func FindRoots(repoRoot string) ([]Root, error) {
	return FindRootsContext(context.Background(), repoRoot)
}

// FindRootsContext walks repoRoot for TypeScript project markers.
func FindRootsContext(ctx context.Context, repoRoot string) ([]Root, error) {
	if ctx == nil {
		return nil, terrors.New(terrors.CodeInvalid, "tsrepo.FindRootsContext", "context is required")
	}
	repo := strings.TrimSpace(repoRoot)
	if repo == "" {
		return nil, terrors.New(terrors.CodeInvalid, "tsrepo.FindRoots", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInvalid, "tsrepo.FindRoots", "abs repo").
			With("repo", repo)
	}
	if resolved, err := filepath.EvalSymlinks(absRepo); err == nil {
		absRepo = resolved
	}

	ignored := gitignored.For(absRepo)
	seen := map[string]struct{}{}
	var roots []Root
	err = filepath.WalkDir(absRepo, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return terrors.Wrap(walkErr, terrors.CodeUnavailable, "tsrepo.FindRoots", "walk").
				With("path", path)
		}
		if d.IsDir() {
			if path != absRepo && (SkipDir(d.Name()) || ignored.Has(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		switch d.Name() {
		case "package.json", "tsconfig.json":
		default:
			return nil
		}
		dir := filepath.Dir(path)
		if _, ok := seen[dir]; ok {
			return nil
		}
		seen[dir] = struct{}{}
		rel, err := filepath.Rel(absRepo, dir)
		if err != nil {
			return terrors.Wrap(err, terrors.CodeInternal, "tsrepo.FindRoots", "rel root").
				With("dir", dir)
		}
		roots = append(roots, Root{Dir: dir, Rel: filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, terrors.Wrap(err, terrors.CodeCanceled, "tsrepo.FindRoots", "canceled").
				With("repo", absRepo)
		}
		if _, ok := terrors.CodeOf(err); ok {
			return nil, err
		}
		return nil, terrors.Wrap(err, terrors.CodeUnavailable, "tsrepo.FindRoots", "walk repo").
			With("repo", absRepo)
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].Rel < roots[j].Rel })
	return roots, nil
}

// OutermostRoots drops roots nested under another discovered root.
func OutermostRoots(roots []Root) []Root {
	if len(roots) < 2 {
		return roots
	}
	sorted := append([]Root(nil), roots...)
	sort.Slice(sorted, func(i, j int) bool {
		if len(sorted[i].Rel) != len(sorted[j].Rel) {
			return len(sorted[i].Rel) < len(sorted[j].Rel)
		}
		return sorted[i].Rel < sorted[j].Rel
	})
	var out []Root
	for _, r := range sorted {
		covered := false
		rel := r.Rel
		if rel == "." {
			out = []Root{r}
			break
		}
		for _, parent := range out {
			if parent.Rel == "." || strings.HasPrefix(rel, parent.Rel+"/") {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, r)
		}
	}
	return out
}

// HasTypeScriptRoot reports whether FindRoots would return at least one root.
func HasTypeScriptRoot(repoRoot string) (bool, error) {
	roots, err := FindRoots(repoRoot)
	if err != nil {
		return false, err
	}
	return len(roots) > 0, nil
}

// SkipDir reports directories that must not be walked for roots or packages.
// It skips testdata as the go tool does, so fixtures stay out of the graph.
func SkipDir(name string) bool {
	switch name {
	case ".git", ".cursor", ".typology", "node_modules", "vendor",
		"dist", "build", "coverage", "out", "generated",
		".next", ".nuxt", ".output", ".vite", "storybook-static", "testdata":
		return true
	default:
		return false
	}
}
