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

// expectedCasesFile lists every cable into a fixture's container.
const expectedCasesFile = "expected-cases.txt"

// Each fixture under testdata/locator is a module with a container, and an
// expected-cases.txt beside it listing every cable into the container as
// "source -> target: case [fields]". A folder without that file, such as
// typescript, holds one fixture per subfolder. The test fails on any cable
// missing from the file, any line with no cable, and any case or field
// mismatch.
func TestBuild_locatorFixtures(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "locator"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range locatorFixtures(t, root) {
		dir := filepath.Join(root, name)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := readExpectedCases(t, filepath.Join(dir, expectedCasesFile))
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

// locatorFixtures returns the folders under root, and one level below,
// that hold an expected-cases file, relative to root.
func locatorFixtures(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), expectedCasesFile)); err == nil {
			out = append(out, entry.Name())
			continue
		}
		subs, err := os.ReadDir(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, sub := range subs {
			if sub.IsDir() {
				out = append(out, filepath.Join(entry.Name(), sub.Name()))
			}
		}
	}
	return out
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
// TypeScript package with no record of the names it uses.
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
// importer whose names typology can't read keeps the layer rule. An importer
// with an unknown role still counts when it looks a container up, and stays
// listed as unclassified.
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
		"internal/misc":   {containerCase: assemblygraph.CaseLocator, precision: assemblygraph.PrecisionSyntax, wrongWay: true, unclassified: true},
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

// A TypeScript importer of a module singleton gets its case from the names
// it uses, and only a locator counts as wrong-way, with the members it reads
// as the reason. Every importer is a server, on the container's own layer,
// so the layer rule alone would flag none of them.
func TestFromHarvest_typeScriptContainerCases(t *testing.T) {
	t.Parallel()
	checkSingletonCases(t, sourceindex.LangTypeScript, "src/runtime", sourceindex.PackageEvidence{
		ExportedDecls:   []string{"AppRuntime", "container"},
		ExportedFuncs:   []string{"createContainer", "currentRuntime"},
		ExportedVars:    []string{"container"},
		GlobalAccessors: []string{"currentRuntime"},
	}, map[string]singletonCase{
		"src/routes": {
			use:  sourceindex.ImportUse{Names: []string{"container"}, Fields: map[string][]string{"container": {"db", "get"}}},
			want: singletonWant{assemblygraph.CaseLocator, "server reads container container.db, container.get", true},
		},
		"src/jobs": {
			use:  sourceindex.ImportUse{Names: []string{"currentRuntime"}},
			want: singletonWant{assemblygraph.CaseLocator, "server reads container currentRuntime()", true},
		},
		"src/setup": {
			use:  sourceindex.ImportUse{Names: []string{"container"}, Fields: map[string][]string{"container": {"get", "register"}}},
			want: singletonWant{containerCase: assemblygraph.CaseRoot},
		},
		"src/handler": {
			use:  sourceindex.ImportUse{Names: []string{"AppRuntime"}, Types: []string{"AppRuntime"}, Fields: map[string][]string{"AppRuntime": {"db"}}},
			want: singletonWant{containerCase: assemblygraph.CaseParameter},
		},
	})
}

func TestFromHarvest_pythonContainerCases(t *testing.T) {
	t.Parallel()
	checkSingletonCases(t, sourceindex.LangPython, "shop/runtime", sourceindex.PackageEvidence{
		ExportedDecls:   []string{"AppRuntime", "container"},
		ExportedFuncs:   []string{"init", "get_container"},
		ExportedVars:    []string{"container"},
		GlobalAccessors: []string{"get_container"},
	}, map[string]singletonCase{
		"shop/routes": {
			use:  sourceindex.ImportUse{Names: []string{"container"}, Fields: map[string][]string{"container": {"db"}}},
			want: singletonWant{assemblygraph.CaseLocator, "server reads container container.db", true},
		},
		"shop/jobs": {
			use:  sourceindex.ImportUse{Names: []string{"AppRuntime", "get_container"}, Types: []string{"AppRuntime"}},
			want: singletonWant{assemblygraph.CaseLocator, "server reads container get_container()", true},
		},
		"shop/setup": {
			use:  sourceindex.ImportUse{Names: []string{"init"}},
			want: singletonWant{containerCase: assemblygraph.CaseRoot},
		},
		"shop/wiring": {
			use:  sourceindex.ImportUse{Names: []string{"container"}, Fields: map[string][]string{"container": {"register_singleton"}}},
			want: singletonWant{containerCase: assemblygraph.CaseRoot},
		},
		"shop/handler": {
			use:  sourceindex.ImportUse{Names: []string{"AppRuntime"}, Types: []string{"AppRuntime"}, Fields: map[string][]string{"AppRuntime": {"db"}}},
			want: singletonWant{containerCase: assemblygraph.CaseParameter},
		},
	})
}

// singletonWant is the judgement expected on one cable into a container.
type singletonWant struct {
	containerCase, reason string
	wrongWay              bool
}

// singletonCase is one importer of a module singleton: its record of names
// and the judgement expected on its cable.
type singletonCase struct {
	use  sourceindex.ImportUse
	want singletonWant
}

// checkSingletonCases builds a harvest with one container at target, whose
// evidence is tgt, and one server importer per case, then checks each cable.
func checkSingletonCases(t *testing.T, lang, target string, tgt sourceindex.PackageEvidence, cases map[string]singletonCase) {
	t.Helper()
	tgt.Path, tgt.Language = target, lang
	h := evidence.Result{
		Graph: map[string][]string{target: {}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			{Path: target, Role: sourceindex.RoleContainer, Confidence: 0.9, Language: lang},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{lang + ":" + target: tgt}},
	}
	for p, c := range cases {
		h.Graph[p] = []string{target}
		h.Topo.Packages = append(h.Topo.Packages, sourceindex.RoleNode{Path: p, Role: sourceindex.RoleHTTPSurface, Confidence: 0.9, Language: lang})
		h.Index.Packages[lang+":"+p] = sourceindex.PackageEvidence{
			Path: p, Language: lang,
			ImportUses: map[string]sourceindex.ImportUse{target: c.use},
		}
	}
	g := assemblygraph.FromHarvest(h)
	pathByID := map[string]string{}
	for _, n := range g.Nodes {
		pathByID[n.ID] = n.Path
	}
	seen := 0
	for _, e := range g.Edges {
		c, ok := cases[pathByID[e.Source]]
		if !ok {
			continue
		}
		seen++
		if got := (singletonWant{e.ContainerCase, e.WrongWayReason, e.WrongWay}); got != c.want {
			t.Errorf("%s: got %+v, want %+v", e.ID, got, c.want)
		}
	}
	if seen != len(cases) {
		t.Fatalf("saw %d cables into the container, want %d: %+v", seen, len(cases), g.Edges)
	}
}
