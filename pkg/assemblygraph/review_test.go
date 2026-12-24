package assemblygraph_test

import (
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

// A suspected dto needs a review only when a cable would be wrong-way if the
// suspicion were right. Until then no cable of its counts as wrong-way.
func TestBuild_needsReview(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "go.mod"), "module example.com/mill\n\ngo 1.22\n")
	mustWrite(t, filepath.Join(root, "web", "web.go"),
		"package web\n\nimport \"net/http\"\n\nfunc Serve() error { return http.ListenAndServe(\":80\", nil) }\n\nfunc Name() string { return \"web\" }\n")
	const row = "type Row struct {\n\tID string `json:\"id\"`\n}\n\n"
	mustWrite(t, filepath.Join(root, "climbs", "climbs.go"),
		"package climbs\n\nimport \"example.com/mill/web\"\n\n"+row+"func NewRow() Row { return Row{ID: web.Name()} }\n")
	mustWrite(t, filepath.Join(root, "quiet", "quiet.go"),
		"package quiet\n\nimport \"runtime\"\n\n"+row+"func NewRow() Row { return Row{ID: runtime.Version()} }\n")
	mustWrite(t, filepath.Join(root, "main.go"),
		"package main\n\nimport (\n\t\"example.com/mill/climbs\"\n\t\"example.com/mill/quiet\"\n)\n\nfunc main() { _, _ = climbs.NewRow(), quiet.NewRow() }\n")

	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"climbs": true, "quiet": false}
	for _, n := range g.Nodes {
		review, ok := want[n.Path]
		if !ok {
			continue
		}
		delete(want, n.Path)
		if n.Role != "unknown" || n.CandidateRole != "dto" || n.NeedsReview != review {
			t.Errorf("%s: role=%q candidate=%q needsReview=%v, want unknown, dto and %v", n.Path, n.Role, n.CandidateRole, n.NeedsReview, review)
		}
	}
	if len(want) > 0 {
		t.Errorf("packages missing from the graph: %v", want)
	}
	for _, e := range g.Edges {
		if e.WrongWay {
			t.Errorf("cable %s is wrong-way: %s", e.ID, e.WrongWayReason)
		}
	}
}
