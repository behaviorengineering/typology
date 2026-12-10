package corpus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"

	"github.com/behaviorengineering/typology/pkg/assemblygraph"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// WrongWayEdge is one edge the graph counts as wrong-way.
type WrongWayEdge struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Baseline is the stored result for one corpus repository. It keeps the
// counts and the wrong-way edges, not the whole graph, so baselines stay
// small enough to review in a pull request.
type Baseline struct {
	Repo     string         `json:"repo"`
	Commit   string         `json:"commit"`
	Nodes    int            `json:"nodes"`
	Edges    int            `json:"edges"`
	WrongWay []WrongWayEdge `json:"wrongWay"`
}

// Measure reduces a graph to the baseline for repo.
func Measure(repo Repo, g assemblygraph.Graph) Baseline {
	b := Baseline{
		Repo:     repo.Name,
		Commit:   repo.Commit,
		Nodes:    len(g.Nodes),
		Edges:    len(g.Edges),
		WrongWay: []WrongWayEdge{},
	}
	for _, e := range g.Edges {
		if e.WrongWay {
			b.WrongWay = append(b.WrongWay, WrongWayEdge{ID: e.ID, Reason: e.WrongWayReason})
		}
	}
	sort.Slice(b.WrongWay, func(i, j int) bool { return b.WrongWay[i].ID < b.WrongWay[j].ID })
	return b
}

// ReadBaseline reads a stored baseline.
func ReadBaseline(path string) (Baseline, error) {
	const op = "corpus.ReadBaseline"
	raw, err := os.ReadFile(path) //nolint:gosec // the path is a baseline file under the corpus folder.
	if err != nil {
		return Baseline{}, terrors.Wrap(err, terrors.CodeNotFound, op, "read baseline").With("path", path)
	}
	var b Baseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return Baseline{}, terrors.Wrap(err, terrors.CodeInvalid, op, "parse baseline").With("path", path)
	}
	return b, nil
}

// WriteBaseline writes b as indented JSON with a trailing newline.
func WriteBaseline(path string, b Baseline) error {
	const op = "corpus.WriteBaseline"
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, op, "create baseline folder").With("path", path)
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInternal, op, "encode baseline").With("repo", b.Repo)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, op, "write baseline").With("path", path)
	}
	return nil
}

// Diff is the change between a stored baseline and a fresh measurement.
type Diff struct {
	Repo          string
	CommitChanged bool
	NodesBefore   int
	NodesAfter    int
	EdgesBefore   int
	EdgesAfter    int
	WrongBefore   int
	WrongAfter    int
	// Added edges newly count as wrong-way. A person must judge each one a real fault.
	Added []WrongWayEdge
	// Removed edges stopped counting. Each keeps the reason it used to count.
	Removed []WrongWayEdge
}

// Compare diffs a fresh measurement against the stored baseline.
func Compare(before, after Baseline) Diff {
	d := Diff{
		Repo:          after.Repo,
		CommitChanged: before.Commit != after.Commit,
		NodesBefore:   before.Nodes,
		NodesAfter:    after.Nodes,
		EdgesBefore:   before.Edges,
		EdgesAfter:    after.Edges,
		WrongBefore:   len(before.WrongWay),
		WrongAfter:    len(after.WrongWay),
	}
	old := map[string]WrongWayEdge{}
	for _, e := range before.WrongWay {
		old[e.ID] = e
	}
	fresh := map[string]bool{}
	for _, e := range after.WrongWay {
		fresh[e.ID] = true
		if _, ok := old[e.ID]; !ok {
			d.Added = append(d.Added, e)
		}
	}
	for _, e := range before.WrongWay {
		if !fresh[e.ID] {
			d.Removed = append(d.Removed, e)
		}
	}
	return d
}

// Blocking reports whether the diff needs a person to accept it: any
// wrong-way edge added or removed, or a changed pin. Node and edge counts
// are reported but do not block on their own.
func (d Diff) Blocking() bool {
	return d.CommitChanged || len(d.Added) > 0 || len(d.Removed) > 0
}

const reportTemplate = `{{.Repo}}: nodes {{.NodesBefore}} -> {{.NodesAfter}}, edges {{.EdgesBefore}} -> {{.EdgesAfter}}, wrong-way {{.WrongBefore}} -> {{.WrongAfter}}
{{- if .CommitChanged}}
  pin changed: the baseline was measured at another commit
{{- end}}
{{- range .Added}}
  + {{.ID}}: {{.Reason}}
{{- end}}
{{- range .Removed}}
  - {{.ID}}: {{.Reason}}
{{- end}}
`

var report = template.Must(template.New("diff").Parse(reportTemplate))

// Report renders the diff for a person to review.
func (d Diff) Report() string {
	var b strings.Builder
	if err := report.Execute(&b, d); err != nil {
		return d.Repo + ": report failed: " + err.Error()
	}
	return b.String()
}
