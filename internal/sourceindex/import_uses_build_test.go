package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuild_keysImportUsesByRepoPath(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/probe\n\ngo 1.26.5\n")
	// The folder name differs from the package name, so the scan must take
	// the qualifier from go list, not from the import path.
	mustWrite(t, filepath.Join(repo, "internal", "app-runtime", "runtime.go"), `package runtime

type Runtime struct{ Store any }

var std = &Runtime{}

func Default() *Runtime { return std }
`)
	mustWrite(t, filepath.Join(repo, "internal", "job", "job.go"), `package job

import "example.com/probe/internal/app-runtime"

func Run() any { return runtime.Default().Store }
`)
	idx, err := sourceindex.Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	job, ok := idx.Package("internal/job")
	if !ok {
		t.Fatal("internal/job not indexed")
	}
	want := map[string]sourceindex.ImportUse{"internal/app-runtime": {Names: []string{"Default"}}}
	if !reflect.DeepEqual(job.ImportUses, want) {
		t.Fatalf("job import uses\n got %#v\nwant %#v", job.ImportUses, want)
	}
	rt, _ := idx.Package("internal/app-runtime")
	if !reflect.DeepEqual(rt.GlobalAccessors, []string{"Default"}) {
		t.Fatalf("runtime accessors = %v, want [Default]", rt.GlobalAccessors)
	}
	keyed, _ := sourceindex.WithLanguageKeys(idx, nil)
	got := keyed.Packages["go:internal/job"].ImportUses
	if _, ok := got["go:internal/app-runtime"]; !ok {
		t.Fatalf("language-keyed import uses = %#v, want key go:internal/app-runtime", got)
	}
}
