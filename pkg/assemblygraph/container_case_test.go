package assemblygraph_test

import (
	"bufio"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

const caseNone = "none"

// Each fixture under testdata/locator is a module with a container, and an
// expected-cases.txt beside it listing every cable into the container as
// "source -> target: case [fields]". The test fails on any cable missing from
// the file, any line with no cable, and any case or field mismatch.
func TestBuild_locatorFixtures(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "locator"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		t.Run(entry.Name(), func(t *testing.T) {
			t.Parallel()
			want := readExpectedCases(t, filepath.Join(dir, "expected-cases.txt"))
			g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: dir})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if got := containerCases(g); !reflect.DeepEqual(got, want) {
				t.Fatalf("container cases:\n got  %v\n want %v", got, want)
			}
		})
	}
}

func readExpectedCases(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		edge, judgement, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("%s: bad line %q", path, line)
		}
		out[strings.TrimSpace(edge)] = strings.TrimSpace(judgement)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// containerCases renders every cable into a container node as the
// expected-cases file writes it.
func containerCases(g assemblygraph.Graph) map[string]string {
	pathByID := map[string]string{}
	containers := map[string]bool{}
	for _, n := range g.Nodes {
		pathByID[n.ID] = n.Path
		containers[n.ID] = n.Role == sourceindex.RoleContainer
	}
	out := map[string]string{}
	for _, e := range g.Edges {
		if !containers[e.Target] {
			continue
		}
		judgement := e.ContainerCase
		if judgement == "" {
			judgement = caseNone
		}
		if len(e.AdvisoryFields) > 0 {
			judgement += " " + strings.Join(e.AdvisoryFields, ",")
		}
		out[pathByID[e.Source]+" -> "+pathByID[e.Target]] = judgement
	}
	return out
}

// containerHarvest is a container at internal/runtime with the accessor
// Default, imported by Go packages that use it in each way, and by one
// TypeScript package whose names typology can't read yet.
func containerHarvest(uses map[string]sourceindex.ImportUse, roles map[string]string) evidence.Result {
	const target = "internal/runtime"
	h := evidence.Result{
		Graph: map[string][]string{target: {}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			{Path: target, Role: sourceindex.RoleContainer, Confidence: 0.9, Language: sourceindex.LangGo},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
			"go:" + target: {Path: target, Language: sourceindex.LangGo, GlobalAccessors: []string{"Default"}},
		}},
	}
	paths := make([]string, 0, len(roles))
	for p := range roles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		lang := sourceindex.LangGo
		if strings.HasPrefix(p, "web/") {
			lang = sourceindex.LangTypeScript
		}
		h.Graph[p] = []string{target}
		h.Topo.Packages = append(h.Topo.Packages, sourceindex.RoleNode{Path: p, Role: roles[p], Confidence: 0.9, Language: lang})
		ev := sourceindex.PackageEvidence{Path: p, Language: lang}
		if use, ok := uses[p]; ok {
			ev.ImportUses = map[string]sourceindex.ImportUse{"go:" + target: use}
		}
		h.Index.Packages[lang+":"+p] = ev
	}
	return h
}

// Only a locator cable into a container counts as wrong-way, whatever the
// layers of its ends. A root, parameter or caseless cable never counts. An
// importer whose names typology can't read keeps the layer rule.
func TestFromHarvest_containerCases(t *testing.T) {
	t.Parallel()
	roles := map[string]string{
		"internal/api":    sourceindex.RoleHTTPSurface,
		"internal/jobs":   sourceindex.RoleAdapter,
		"internal/shape":  sourceindex.RoleDTO,
		"internal/health": sourceindex.RoleAdapter,
		"internal/dotted": sourceindex.RoleAdapter,
		"internal/misc":   sourceindex.RoleUnknown,
		"web/panel":       sourceindex.RoleAdapter,
	}
	uses := map[string]sourceindex.ImportUse{
		"internal/api":    {Names: []string{"Default"}},
		"internal/jobs":   {Names: []string{"Default", "Init"}},
		"internal/shape":  {Names: []string{"Runtime"}, Types: []string{"Runtime"}, Fields: map[string][]string{"Runtime": {"Store", "Bus", "Store"}}},
		"internal/health": {Names: []string{"Ready"}},
		"internal/dotted": {Dot: true},
		"internal/misc":   {Names: []string{"Default"}},
	}
	g := assemblygraph.FromHarvest(containerHarvest(uses, roles))
	type want struct {
		containerCase, advisory, precision string
		fields                             []string
		wrongWay, unclassified             bool
	}
	wants := map[string]want{
		"internal/api":    {containerCase: assemblygraph.CaseLocator, precision: assemblygraph.PrecisionSyntax, wrongWay: true},
		"internal/jobs":   {containerCase: assemblygraph.CaseRoot, precision: assemblygraph.PrecisionSyntax},
		"internal/shape":  {containerCase: assemblygraph.CaseParameter, advisory: assemblygraph.AdvisoryWholeRuntime, precision: assemblygraph.PrecisionSyntax, fields: []string{"Bus", "Store"}},
		"internal/health": {},
		"internal/dotted": {wrongWay: true},
		"internal/misc":   {containerCase: assemblygraph.CaseLocator, precision: assemblygraph.PrecisionSyntax, unclassified: true},
		"web/panel":       {wrongWay: true},
	}
	pathByID := map[string]string{}
	for _, n := range g.Nodes {
		pathByID[n.ID] = n.Path
	}
	seen := 0
	for _, e := range g.Edges {
		w, ok := wants[pathByID[e.Source]]
		if !ok {
			continue
		}
		seen++
		got := want{e.ContainerCase, e.Advisory, e.Precision, e.AdvisoryFields, e.WrongWay, e.Unclassified}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("%s: got %+v, want %+v", e.ID, got, w)
		}
		if e.WrongWay != (e.WrongWayReason != "") {
			t.Errorf("%s: wrongWay %v with reason %q", e.ID, e.WrongWay, e.WrongWayReason)
		}
	}
	if seen != len(wants) {
		t.Fatalf("saw %d cables into the container, want %d: %+v", seen, len(wants), g.Edges)
	}
}
