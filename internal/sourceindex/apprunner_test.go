package sourceindex_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

const appRunnerMain = `package main

import (
	"context"

	"example.com/runner/app"
)

func main() {
	_ = app.Run(context.Background(), app.Options{})
}
`

const appRunnerStore = `package store

type Store struct{}

func Open() (*Store, error) { return &Store{}, nil }
`

func TestAppRunner_go(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		files      map[string]string
		wantRunner bool
	}{
		{
			name: "main_hands_the_process_to_run",
			files: map[string]string{
				"cmd/server/main.go": appRunnerMain,
				"store/store.go":     appRunnerStore,
				"app/app.go": `package app

import (
	"context"

	"example.com/runner/store"
)

type Options struct{ Addr string }

type App struct{ store *store.Store }

func New(opts Options) (*App, error) {
	s, err := store.Open()
	if err != nil {
		return nil, err
	}
	return &App{store: s}, nil
}

func Run(ctx context.Context, opts Options) error {
	a, err := New(opts)
	if err != nil {
		return err
	}
	_ = a
	<-ctx.Done()
	return nil
}
`,
			},
			wantRunner: true,
		},
		{
			name: "test_support_importer_still_counts_as_main_only",
			files: map[string]string{
				"cmd/server/main.go": appRunnerMain,
				"store/store.go":     appRunnerStore,
				"app/app.go": `package app

import "context"

type Options struct{}

func Run(ctx context.Context, opts Options) error { return nil }
`,
				"apptest/harness.go": `package apptest

import (
	"context"
	"testing"

	"example.com/runner/app"
)

func Start(t *testing.T) {
	t.Helper()
	_ = app.Run(context.Background(), app.Options{})
}
`,
			},
			wantRunner: true,
		},
		{
			name: "provider_without_a_run_function",
			files: map[string]string{
				"store/store.go": appRunnerStore,
				"cmd/server/main.go": `package main

import "example.com/runner/app"

func main() {
	_, _ = app.New()
}
`,
				"app/app.go": `package app

import "example.com/runner/store"

type Service struct{ store *store.Store }

func New() (*Service, error) { return &Service{}, nil }
`,
			},
			wantRunner: false,
		},
		{
			name: "library_importer",
			files: map[string]string{
				"cmd/server/main.go": appRunnerMain,
				"store/store.go":     appRunnerStore,
				"app/app.go": `package app

import "context"

type Options struct{}

func Run(ctx context.Context, opts Options) error { return nil }
`,
				"jobs/jobs.go": `package jobs

import (
	"context"

	"example.com/runner/app"
)

func Nightly(ctx context.Context) error { return app.Run(ctx, app.Options{}) }
`,
			},
			wantRunner: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/runner\n\ngo 1.26.5\n")
			for rel, body := range tc.files {
				mustWrite(t, filepath.Join(repo, rel), body)
			}
			h, err := evidence.Harvest(evidence.HarvestOptions{RepoRoot: repo})
			if err != nil {
				t.Fatal(err)
			}
			node := findRoleNode(t, h.Topo, "app")
			isRunner := node.Role == sourceindex.RoleEntrypoint && slices.Contains(node.Evidence, "app_runner")
			if isRunner != tc.wantRunner {
				t.Fatalf("app: role %q evidence %v, want app runner %v", node.Role, node.Evidence, tc.wantRunner)
			}
		})
	}
}

func findRoleNode(t *testing.T, topo sourceindex.RoleTopology, path string) sourceindex.RoleNode {
	t.Helper()
	for _, n := range topo.Packages {
		if n.Path == path {
			return n
		}
	}
	t.Fatalf("package %q not in topology", path)
	return sourceindex.RoleNode{}
}
