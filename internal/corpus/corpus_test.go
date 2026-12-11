package corpus_test

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/behaviorengineering/typology/internal/corpus"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

var update = flag.Bool("update", false, "write fresh corpus baselines instead of comparing")

const (
	corpusDir   = "../../testdata/corpus"
	baselineDir = "../../testdata/corpus/baselines"
	// The budget bounds the whole run: a shallow fetch of every repository
	// in every language list, plus Go module downloads, on a cold cache.
	corpusBudget = 60 * time.Minute
)

func TestLoadManifests_everyCorpusIsValid(t *testing.T) {
	t.Parallel()
	langs, err := corpus.LoadManifests(corpusDir)
	if err != nil {
		t.Fatalf("load manifests: %v", err)
	}
	seen := map[string]bool{}
	for _, lang := range langs {
		seen[lang.Name] = true
		if len(lang.Manifest.Repos) < 4 {
			t.Errorf("%s: want a corpus of several repositories, got %d", lang.Name, len(lang.Manifest.Repos))
		}
	}
	for _, want := range []string{"go", "typescript"} {
		if !seen[want] {
			t.Errorf("no %s corpus list in %s", want, corpusDir)
		}
	}
}

func TestLoadManifests_namesEachListByItsFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	body := `repos:
  - name: sample
    url: https://example.com/sample
    commit: 0123456789abcdef0123456789abcdef01234567
    licence: MIT
    pattern: framework
    reason: shows a container
`
	for _, name := range []string{"typescript.yaml", "go.yaml", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	langs, err := corpus.LoadManifests(dir)
	if err != nil {
		t.Fatalf("load manifests: %v", err)
	}
	if len(langs) != 2 || langs[0].Name != "go" || langs[1].Name != "typescript" {
		t.Fatalf("languages = %+v", langs)
	}
}

func TestLoadManifests_rejectsAnEmptyFolderAndABadList(t *testing.T) {
	t.Parallel()
	if _, err := corpus.LoadManifests(t.TempDir()); err == nil {
		t.Fatal("a folder with no lists must fail")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "typescript.yaml"), []byte("repos: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := corpus.LoadManifests(dir); err == nil {
		t.Fatal("an empty list must fail")
	}
}

func TestLoadManifest_rejectsBadEntries(t *testing.T) {
	t.Parallel()
	good := `  - name: sample
    url: https://example.com/sample
    commit: 0123456789abcdef0123456789abcdef01234567
    licence: MIT
    pattern: accessor
    reason: shows a global accessor
`
	cases := map[string]string{
		"empty":     "repos: []\n",
		"short sha": "repos:\n" + strings.Replace(good, "0123456789abcdef0123456789abcdef01234567", "abc123", 1),
		"http url":  "repos:\n" + strings.Replace(good, "https://", "http://", 1),
		"pattern":   "repos:\n" + strings.Replace(good, "accessor", "magic", 1),
		"duplicate": "repos:\n" + good + good,
		"no reason": "repos:\n" + strings.Replace(good, "shows a global accessor", `""`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "go.yaml")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := corpus.LoadManifest(path); err == nil {
				t.Fatalf("want an error for %s", name)
			}
		})
	}
}

func TestMeasure_keepsOnlyWrongWayEdgesSorted(t *testing.T) {
	t.Parallel()
	g := assemblygraph.Graph{
		Nodes: []assemblygraph.Node{{ID: "a"}, {ID: "b"}, {ID: "c"}},
		Edges: []assemblygraph.Edge{
			{ID: "c__a", WrongWay: true, WrongWayReason: "dto imports outer"},
			{ID: "a__b"},
			{ID: "b__a", WrongWay: true, WrongWayReason: "adapter imports outer"},
		},
	}
	b := corpus.Measure(corpus.Repo{Name: "sample", Commit: "abc"}, g)
	if b.Nodes != 3 || b.Edges != 3 {
		t.Fatalf("counts = %d nodes, %d edges", b.Nodes, b.Edges)
	}
	if len(b.WrongWay) != 2 || b.WrongWay[0].ID != "b__a" || b.WrongWay[1].ID != "c__a" {
		t.Fatalf("wrong-way = %+v", b.WrongWay)
	}
}

func TestCompare_listsAddedAndRemovedWithReasons(t *testing.T) {
	t.Parallel()
	before := corpus.Baseline{Repo: "sample", Commit: "abc", Nodes: 3, Edges: 3, WrongWay: []corpus.WrongWayEdge{
		{ID: "a__b", Reason: "old reason"},
		{ID: "b__c", Reason: "kept"},
	}}
	after := corpus.Baseline{Repo: "sample", Commit: "abc", Nodes: 3, Edges: 4, WrongWay: []corpus.WrongWayEdge{
		{ID: "b__c", Reason: "kept"},
		{ID: "c__d", Reason: "new reason"},
	}}
	d := corpus.Compare(before, after)
	if !d.Blocking() {
		t.Fatal("added and removed edges must block")
	}
	if len(d.Added) != 1 || d.Added[0].ID != "c__d" {
		t.Fatalf("added = %+v", d.Added)
	}
	if len(d.Removed) != 1 || d.Removed[0].Reason != "old reason" {
		t.Fatalf("removed = %+v", d.Removed)
	}
	report := d.Report()
	for _, want := range []string{"wrong-way 2 -> 2", "+ c__d: new reason", "- a__b: old reason"} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q:\n%s", want, report)
		}
	}
}

func TestCompare_countChangesAloneDoNotBlock(t *testing.T) {
	t.Parallel()
	before := corpus.Baseline{Repo: "sample", Commit: "abc", Nodes: 3, Edges: 3, WrongWay: []corpus.WrongWayEdge{}}
	after := corpus.Baseline{Repo: "sample", Commit: "abc", Nodes: 4, Edges: 5, WrongWay: []corpus.WrongWayEdge{}}
	if corpus.Compare(before, after).Blocking() {
		t.Fatal("node and edge counts alone must not block")
	}
	after.Commit = "def"
	if !corpus.Compare(before, after).Blocking() {
		t.Fatal("a changed pin must block")
	}
}

func TestBaseline_roundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "go", "sample.json")
	want := corpus.Baseline{Repo: "sample", Commit: "abc", Nodes: 2, Edges: 1, WrongWay: []corpus.WrongWayEdge{{ID: "a__b", Reason: "r"}}}
	if err := corpus.WriteBaseline(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := corpus.ReadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	if d := corpus.Compare(want, got); d.Blocking() || got.Nodes != 2 {
		t.Fatalf("round trip changed the baseline: %+v", got)
	}
}

func TestCheckout_needsDeadline(t *testing.T) {
	t.Parallel()
	c := corpus.CheckoutConfig{CacheDir: t.TempDir()}
	repo := corpus.Repo{Name: "sample", URL: "https://example.com/sample", Commit: "0123456789abcdef0123456789abcdef01234567"}
	if _, err := c.Checkout(context.Background(), repo); err == nil {
		t.Fatal("checkout without a deadline must fail before any fetch")
	}
}

// TestCorpus fetches every pinned repository in every language list, builds
// its cable board and compares it with the stored baseline in
// baselines/<language>/. It runs only when TYPOLOGY_CORPUS=1,
// because it needs the network and several minutes. With -update it writes
// the fresh results as the new baselines for a person to review.
func TestCorpus(t *testing.T) {
	if os.Getenv("TYPOLOGY_CORPUS") != "1" {
		t.Skip("set TYPOLOGY_CORPUS=1 to run the corpus check")
	}
	langs, err := corpus.LoadManifests(corpusDir)
	if err != nil {
		t.Fatalf("load manifests: %v", err)
	}
	cache := os.Getenv("TYPOLOGY_CORPUS_CACHE")
	if cache == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			t.Fatalf("no cache dir: %v", err)
		}
		cache = filepath.Join(userCache, "typology", "corpus")
	}
	ctx, cancel := context.WithTimeout(context.Background(), corpusBudget)
	defer cancel()
	checkout := corpus.CheckoutConfig{CacheDir: cache}
	for _, lang := range langs {
		t.Run(lang.Name, func(t *testing.T) {
			for _, repo := range lang.Manifest.Repos {
				t.Run(repo.Name, func(t *testing.T) {
					measureRepo(ctx, t, checkout, filepath.Join(baselineDir, lang.Name), repo)
				})
			}
		})
	}
}

// measureRepo checks out one pinned repository, measures its cable board and
// compares it with the baseline in baselines, or rewrites it under -update.
func measureRepo(ctx context.Context, t *testing.T, checkout corpus.CheckoutConfig, baselines string, repo corpus.Repo) {
	t.Helper()
	dir, err := checkout.Checkout(ctx, repo)
	if err != nil {
		t.Fatalf("checkout: %v", err)
	}
	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: dir, Modules: repo.Modules})
	if err != nil {
		t.Fatalf("build cable board: %v", err)
	}
	fresh := corpus.Measure(repo, g)
	path := filepath.Join(baselines, repo.Name+".json")
	if *update {
		if err := corpus.WriteBaseline(path, fresh); err != nil {
			t.Fatal(err)
		}
		t.Logf("baseline written: %d nodes, %d edges, %d wrong-way", fresh.Nodes, fresh.Edges, len(fresh.WrongWay))
		return
	}
	stored, err := corpus.ReadBaseline(path)
	if err != nil {
		t.Fatalf("no baseline for %s; run make corpus-update and review it: %v", repo.Name, err)
	}
	d := corpus.Compare(stored, fresh)
	t.Log("\n" + d.Report())
	if d.Blocking() {
		t.Errorf("%s changed; review the diff above, then run make corpus-update and commit the baseline", repo.Name)
	}
}
