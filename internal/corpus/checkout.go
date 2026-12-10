package corpus

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// CheckoutConfig says where pinned corpus repositories are cached.
type CheckoutConfig struct {
	// CacheDir holds one folder per repository and commit.
	CacheDir string
}

// Checkout returns a folder holding repo at its pinned commit. It reuses a
// cached folder when its HEAD already matches, and otherwise fetches only
// that commit. The context must carry a deadline, because the fetch goes
// over the network.
func (c CheckoutConfig) Checkout(ctx context.Context, repo Repo) (string, error) {
	const op = "corpus.Checkout"
	if ctx == nil {
		return "", terrors.New(terrors.CodeInvalid, op, "context is required")
	}
	if _, ok := ctx.Deadline(); !ok {
		return "", terrors.New(terrors.CodeInvalid, op, "fetch needs a context deadline")
	}
	if strings.TrimSpace(c.CacheDir) == "" {
		return "", terrors.New(terrors.CodeInvalid, op, "cache dir is required")
	}
	if err := repo.check(); err != nil {
		return "", err
	}
	dir := filepath.Join(c.CacheDir, repo.Name+"@"+repo.Commit[:12])
	if head, err := git(ctx, dir, "rev-parse", "HEAD"); err == nil && head == repo.Commit {
		return dir, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", terrors.Wrap(err, terrors.CodeUnavailable, op, "clear stale checkout").With("dir", dir)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", terrors.Wrap(err, terrors.CodeUnavailable, op, "create checkout dir").With("dir", dir)
	}
	const quiet = "--quiet"
	steps := [][]string{
		{"init", quiet},
		{"remote", "add", "origin", repo.URL},
		{"fetch", quiet, "--depth", "1", "origin", repo.Commit},
		{"checkout", quiet, "--detach", "FETCH_HEAD"},
	}
	for _, args := range steps {
		if err := ctx.Err(); err != nil {
			return "", terrors.Wrap(err, terrors.CodeCanceled, op, "canceled").With("repo", repo.Name)
		}
		if _, err := git(ctx, dir, args...); err != nil {
			return "", terrors.Wrap(err, terrors.CodeUnavailable, op, "fetch pinned commit").
				With("repo", repo.Name).With("step", args[0])
		}
	}
	return dir, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // args are fixed verbs plus the reviewed manifest's url and commit.
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", terrors.Wrap(err, terrors.CodeUnavailable, "corpus.git", "git "+args[0]).
			With("stderr", strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}
