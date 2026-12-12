package assemblygraph_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

func TestBuild_tinyModule(t *testing.T) {
	t.Parallel()
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "tiny-module"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: repo})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(g.Nodes) == 0 {
		t.Fatal("expected nodes")
	}
	if len(g.Edges) == 0 {
		t.Fatal("expected edges")
	}

	byPath := map[string]assemblygraph.Node{}
	for _, n := range g.Nodes {
		byPath[n.Path] = n
		if n.ID == "" || n.Path == "" {
			t.Fatalf("empty id/path: %+v", n)
		}
		if n.Role == "" {
			t.Fatalf("missing role on %s", n.Path)
		}
	}
	board, ok := byPath["internal/board"]
	if !ok {
		t.Fatalf("missing internal/board; paths=%v", pathsOf(g))
	}
	if board.Role != "dto" {
		t.Fatalf("board role=%q, want dto", board.Role)
	}

	var fillsDTO bool
	for _, e := range g.Edges {
		if e.RoleKind == "fills_dto" {
			fillsDTO = true
			break
		}
	}
	if !fillsDTO {
		t.Fatalf("expected at least one fills_dto edge; edges=%v", g.Edges)
	}
}

func TestWriteJSON_roundTrip(t *testing.T) {
	t.Parallel()
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "tiny-module"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: repo})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	out := filepath.Join(t.TempDir(), "assembly-graph.json")
	if err := assemblygraph.WriteJSON(out, g); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var got assemblygraph.Graph
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Nodes) != len(g.Nodes) || len(got.Edges) != len(g.Edges) {
		t.Fatalf("round-trip size mismatch: nodes %d/%d edges %d/%d",
			len(got.Nodes), len(g.Nodes), len(got.Edges), len(g.Edges))
	}
}

func TestNormalizeID(t *testing.T) {
	t.Parallel()
	if got := assemblygraph.NormalizeID("internal/board"); got != "internal__board" {
		t.Fatalf("got %q", got)
	}
	if got := assemblygraph.NormalizeID("."); got != "root" {
		t.Fatalf("root got %q", got)
	}
}

func TestFromHarvest_wrongWayAndUnknownLayer(t *testing.T) {
	t.Parallel()
	h := evidence.Result{
		Graph: map[string][]string{
			"internal/board": {"cmd/demo"},
			"internal/misc":  {},
			"cmd/demo":       {},
		},
		Topo: sourceindex.RoleTopology{
			Packages: []sourceindex.RoleNode{
				{Path: "internal/board", Role: sourceindex.RoleDTO, Confidence: 0.9},
				{Path: "cmd/demo", Role: sourceindex.RoleEntrypoint, Confidence: 0.9},
				{Path: "internal/misc", Role: sourceindex.RoleUnknown, Confidence: 0.4},
			},
		},
	}
	g := assemblygraph.FromHarvest(h)
	byPath := map[string]assemblygraph.Node{}
	for _, n := range g.Nodes {
		byPath[n.Path] = n
	}
	misc, ok := byPath["internal/misc"]
	if !ok {
		t.Fatalf("missing internal/misc; %+v", g.Nodes)
	}
	if misc.Layer != 2 {
		t.Fatalf("unknown role layer=%d want 2", misc.Layer)
	}
	var ww *assemblygraph.Edge
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.Source == assemblygraph.NormalizeID("internal/board") &&
			e.Target == assemblygraph.NormalizeID("cmd/demo") {
			ww = e
			break
		}
	}
	if ww == nil {
		t.Fatalf("missing board->demo edge; %+v", g.Edges)
	}
	if !ww.WrongWay {
		t.Fatalf("expected wrongWay edge, got %+v", ww)
	}
	if strings.TrimSpace(ww.WrongWayReason) == "" {
		t.Fatal("expected wrongWayReason")
	}
	if ww.Unclassified {
		t.Fatalf("dto -> entrypoint has known roles, got unclassified %+v", ww)
	}
}

// A cable with an unknown role at either end is listed as unclassified and
// never counts as wrong-way, even when its layers would say outward.
func TestFromHarvest_unknownRoleIsUnclassifiedNotWrongWay(t *testing.T) {
	t.Parallel()
	h := evidence.Result{
		Graph: map[string][]string{
			"internal/shape": {"internal/misc"},
			"internal/misc":  {"cmd/demo"},
			"cmd/demo":       {},
		},
		Topo: sourceindex.RoleTopology{
			Packages: []sourceindex.RoleNode{
				{Path: "internal/shape", Role: sourceindex.RoleDTO, Confidence: 0.9},
				{Path: "internal/misc", Role: sourceindex.RoleUnknown, Confidence: 0.4},
				{Path: "cmd/demo", Role: sourceindex.RoleEntrypoint, Confidence: 0.9},
			},
		},
	}
	g := assemblygraph.FromHarvest(h)
	want := map[string]bool{
		assemblygraph.NormalizeID("internal/shape") + "__" + assemblygraph.NormalizeID("internal/misc"): true,
		assemblygraph.NormalizeID("internal/misc") + "__" + assemblygraph.NormalizeID("cmd/demo"):       true,
	}
	for _, e := range g.Edges {
		if !want[e.ID] {
			continue
		}
		delete(want, e.ID)
		if e.WrongWay || e.WrongWayReason != "" {
			t.Fatalf("unknown-role edge %s must not be wrong-way: %+v", e.ID, e)
		}
		if !e.Unclassified {
			t.Fatalf("unknown-role edge %s must be unclassified: %+v", e.ID, e)
		}
	}
	if len(want) > 0 {
		t.Fatalf("missing edges %v in %+v", want, g.Edges)
	}
}

// A cable with a generated contract at either end is classified as a contract
// cable and never counts as wrong-way: any layer may import a contract, and a
// generator wrote the contract's own imports.
func TestFromHarvest_contractCablesAreNeverWrongWay(t *testing.T) {
	t.Parallel()
	h := evidence.Result{
		Graph: map[string][]string{
			"internal/shape":   {"api/adminv1"},
			"api/adminv1":      {"internal/metrics", "internal/misc"},
			"internal/metrics": {},
			"internal/misc":    {"api/adminv1"},
			"cmd/demo":         {"api/adminv1"},
		},
		Topo: sourceindex.RoleTopology{
			Packages: []sourceindex.RoleNode{
				{Path: "internal/shape", Role: sourceindex.RoleObservability, Confidence: 0.9},
				{Path: "api/adminv1", Role: sourceindex.RoleContract, Confidence: 0.9},
				{Path: "internal/metrics", Role: sourceindex.RoleHTTPSurface, Confidence: 0.9},
				{Path: "internal/misc", Role: sourceindex.RoleUnknown, Confidence: 0.4},
				{Path: "cmd/demo", Role: sourceindex.RoleEntrypoint, Confidence: 0.9},
			},
		},
	}
	g := assemblygraph.FromHarvest(h)
	seen := 0
	for _, e := range g.Edges {
		if !strings.Contains(e.ID, "api__adminv1") {
			continue
		}
		seen++
		if e.WrongWay || e.WrongWayReason != "" {
			t.Fatalf("contract cable %s must not be wrong-way: %+v", e.ID, e)
		}
		if !e.Contract || e.Unclassified {
			t.Fatalf("contract cable %s must be marked contract and not unclassified: %+v", e.ID, e)
		}
	}
	if seen != 5 {
		t.Fatalf("saw %d contract cables, want 5: %+v", seen, g.Edges)
	}
}

// Test support sits in the outer ring with entrypoints, so its imports of
// production servers and containers point inward and never read as wrong-way.
func TestFromHarvest_testSupportIsOuterRing(t *testing.T) {
	t.Parallel()
	h := evidence.Result{
		Graph: map[string][]string{
			"tests/harness":   {"internal/server", "internal/wiring"},
			"internal/server": {},
			"internal/wiring": {},
		},
		Topo: sourceindex.RoleTopology{
			Packages: []sourceindex.RoleNode{
				{Path: "tests/harness", Role: sourceindex.RoleTestSupport, Confidence: 0.9},
				{Path: "internal/server", Role: sourceindex.RoleHTTPSurface, Confidence: 0.9},
				{Path: "internal/wiring", Role: sourceindex.RoleContainer, Confidence: 0.9},
			},
		},
	}
	g := assemblygraph.FromHarvest(h)
	for _, n := range g.Nodes {
		if n.Path == "tests/harness" && n.Layer != 0 {
			t.Fatalf("test support layer=%d want 0", n.Layer)
		}
	}
	for _, e := range g.Edges {
		if e.WrongWay {
			t.Fatalf("test support cable %s must not be wrong-way: %+v", e.ID, e)
		}
	}
}

func TestBuild_jsonFieldContract(t *testing.T) {
	t.Parallel()
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "tiny-module"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: repo})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) == 0 {
		t.Fatalf("nodes missing: %v", doc["nodes"])
	}
	edges, ok := doc["edges"].([]any)
	if !ok || len(edges) == 0 {
		t.Fatalf("edges missing: %v", doc["edges"])
	}
	node0, ok := nodes[0].(map[string]any)
	if !ok {
		t.Fatal("node0 not object")
	}
	for _, key := range []string{"id", "path", "inDegree", "outDegree", "imports", "importedBy", "isHub", "isLeaf", "layer"} {
		if _, ok := node0[key]; !ok {
			t.Fatalf("node missing key %q: %v", key, node0)
		}
	}
	edge0, ok := edges[0].(map[string]any)
	if !ok {
		t.Fatal("edge0 not object")
	}
	for _, key := range []string{"id", "source", "target"} {
		if _, ok := edge0[key]; !ok {
			t.Fatalf("edge missing key %q: %v", key, edge0)
		}
	}
}

func TestBuild_moduleScope_excludesSibling(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./engine\n\t./lib\n)\n")
	mustWrite(t, filepath.Join(root, "engine", "go.mod"), "module example.com/ws/engine\n\ngo 1.27\n")
	mustWrite(t, filepath.Join(root, "engine", "util", "util.go"), "package util\n\nfunc Help() {}\n")
	mustWrite(t, filepath.Join(root, "engine", "svc", "svc.go"), "package svc\n\nimport \"example.com/ws/engine/util\"\n\nfunc Run() { util.Help() }\n")
	mustWrite(t, filepath.Join(root, "lib", "go.mod"), "module example.com/ws/lib\n\ngo 1.27\n")
	mustWrite(t, filepath.Join(root, "lib", "widget", "widget.go"), "package widget\n\nvar New = 1\n")
	mustWrite(t, filepath.Join(root, "lib", "other", "other.go"), "package other\n\nimport \"example.com/ws/lib/widget\"\n\nfunc Use() { _ = widget.New }\n")

	g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: root, Module: "engine"})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if strings.Contains(n.Path, "widget") || strings.Contains(n.Path, "lib/") {
			t.Fatalf("module=engine should exclude lib, got %q", n.Path)
		}
	}
	found := false
	for _, n := range g.Nodes {
		if strings.Contains(n.Path, "svc") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected engine svc node, got %v", pathsOf(g))
	}
}

func pathsOf(g assemblygraph.Graph) []string {
	out := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, n.Path)
	}
	return out
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A config package is judged by what it imports, not by its layer: it may
// read leaf helpers such as dto, observability and locator, but not a
// server, entrypoint, aggregator, container or adapter.
func TestFromHarvest_configJudgedByTarget(t *testing.T) {
	t.Parallel()
	targets := map[string]string{
		"internal/shapes":    sourceindex.RoleDTO,
		"internal/telemetry": sourceindex.RoleObservability,
		"internal/paths":     sourceindex.RoleLocator,
		"internal/cluster":   sourceindex.RoleAdapter,
		"internal/api":       sourceindex.RoleHTTPSurface,
		"internal/runtime":   sourceindex.RoleContainer,
		"internal/compose":   sourceindex.RoleAggregator,
	}
	wantWrong := map[string]bool{
		"internal/cluster": true, "internal/api": true, "internal/runtime": true, "internal/compose": true,
	}
	h := evidence.Result{Graph: map[string][]string{"internal/config": {}}}
	h.Topo.Packages = append(h.Topo.Packages, sourceindex.RoleNode{Path: "internal/config", Role: sourceindex.RoleConfig, Confidence: 0.9})
	for path, role := range targets {
		h.Graph["internal/config"] = append(h.Graph["internal/config"], path)
		h.Graph[path] = nil
		h.Topo.Packages = append(h.Topo.Packages, sourceindex.RoleNode{Path: path, Role: role, Confidence: 0.9})
	}
	g := assemblygraph.FromHarvest(h)
	seen := 0
	for _, e := range g.Edges {
		if e.Source != assemblygraph.NormalizeID("internal/config") {
			continue
		}
		seen++
		target := strings.ReplaceAll(e.Target, "__", "/")
		if e.WrongWay != wantWrong[target] {
			t.Errorf("config -> %s: wrong-way %v, want %v (%s)", target, e.WrongWay, wantWrong[target], e.WrongWayReason)
		}
	}
	if seen != len(targets) {
		t.Fatalf("saw %d config cables, want %d: %+v", seen, len(targets), g.Edges)
	}
}
