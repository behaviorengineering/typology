package assemblygraph_test

import (
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
	"github.com/behaviorengineering/typology/pkg/catalog"
)

// Each framework a package uses becomes one external container node. Only a
// dig locator counts as wrong-way, and never from an unknown package.
func TestFromHarvest_frameworkNodes(t *testing.T) {
	t.Parallel()
	dig := sourceindex.ImportUse{Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"Invoke"}}, StoredFetch: true}
	h := evidence.Result{
		Graph: map[string][]string{"go:internal/feeder": {"go:internal/misc"}, "go:internal/misc": {}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			{Path: "internal/feeder", Role: sourceindex.RoleAdapter, Language: sourceindex.LangGo},
			{Path: "internal/misc", Role: sourceindex.RoleUnknown, Language: sourceindex.LangGo},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
			"go:internal/feeder": {Path: "internal/feeder", Language: sourceindex.LangGo, FrameworkUses: map[string]sourceindex.ImportUse{
				sourceindex.FrameworkDig: dig,
				sourceindex.FrameworkFx:  {Names: []string{"In"}, Types: []string{"In"}},
			}},
			"go:internal/misc": {Path: "internal/misc", Language: sourceindex.LangGo, FrameworkUses: map[string]sourceindex.ImportUse{
				sourceindex.FrameworkDig: dig,
			}},
		}},
	}
	g := assemblygraph.FromHarvest(h)
	external := map[string]assemblygraph.Node{}
	for _, n := range g.Nodes {
		if n.External {
			external[n.Path] = n
		}
	}
	digNode, ok := external[sourceindex.FrameworkDig]
	if !ok || len(external) != 2 {
		t.Fatalf("external nodes = %+v, want dig and fx", external)
	}
	if digNode.Role != sourceindex.RoleContainer || digNode.InDegree != 2 ||
		!reflect.DeepEqual(digNode.ImportedBy, []string{"go:internal/feeder", "go:internal/misc"}) {
		t.Fatalf("dig node = %+v", digNode)
	}
	type want struct {
		containerCase, advisory string
		wrongWay, unclassified  bool
	}
	wants := map[string]want{
		"go:internal__feeder__go:go.uber.org__dig": {containerCase: assemblygraph.CaseLocator, wrongWay: true},
		"go:internal__feeder__go:go.uber.org__fx":  {containerCase: assemblygraph.CaseParameter},
		"go:internal__misc__go:go.uber.org__dig":   {containerCase: assemblygraph.CaseLocator, unclassified: true},
	}
	for _, e := range g.Edges {
		w, ok := wants[e.ID]
		if !ok {
			continue
		}
		delete(wants, e.ID)
		if got := (want{e.ContainerCase, e.Advisory, e.WrongWay, e.Unclassified}); got != w {
			t.Errorf("%s: got %+v, want %+v", e.ID, got, w)
		}
	}
	if len(wants) > 0 {
		t.Fatalf("missing edges %v in %+v", wants, g.Edges)
	}
}

// A slice board keeps a cable into a framework as an external boundary,
// with no binding check.
func TestProject_externalFrameworkHasNoBinding(t *testing.T) {
	t.Parallel()
	typ := catalog.Typology{
		ID: "demo",
		Slices: []catalog.Slice{{
			ID:   "hatch",
			Owns: []catalog.Component{{ID: "hatch-feeder", Path: "internal/feeder"}},
		}},
	}
	fw := node("go:go.uber.org/dig", sourceindex.RoleContainer)
	fw.Path = sourceindex.FrameworkDig
	fw.External = true
	raw := assemblygraph.Graph{
		Nodes: []assemblygraph.Node{node("internal/feeder", "adapter"), fw},
		Edges: []assemblygraph.Edge{{
			ID:     assemblygraph.NormalizeID("internal/feeder") + "__" + fw.ID,
			Source: assemblygraph.NormalizeID("internal/feeder"),
			Target: fw.ID,
		}},
	}
	g, stats, err := assemblygraph.Project(raw, typ, assemblygraph.ProjectOptions{SliceID: "hatch"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Edges) != 1 || g.Edges[0].BoundaryKind != assemblygraph.BoundaryExternal || g.Edges[0].BindingStatus != "" {
		t.Fatalf("edges = %+v", g.Edges)
	}
	if stats.MissingBindings != 0 || stats.BoundaryEdges != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	for _, n := range g.Nodes {
		if n.ID == fw.ID && (!n.IsBoundary || n.BoundaryKind != assemblygraph.BoundaryExternal) {
			t.Fatalf("framework stub = %+v", n)
		}
	}
}

// A TypeScript package's frameworks become nodes keyed in TypeScript. A
// lookup without wiring is a wrong-way locator whose reason names the
// lookup, a NestJS import with no container name gets no edge, and a
// creator or an entrypoint that looks services up is a root.
func TestFromHarvest_typeScriptFrameworkNodes(t *testing.T) {
	t.Parallel()
	ts := func(path string, uses map[string]sourceindex.ImportUse) sourceindex.PackageEvidence {
		return sourceindex.PackageEvidence{Path: path, Language: sourceindex.LangTypeScript, FrameworkUses: uses}
	}
	h := evidence.Result{
		Graph: map[string][]string{"src/jobs": {}, "src/routes": {}, "src": {}, "scripts": {}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			{Path: "src/jobs", Role: sourceindex.RoleAdapter, Language: sourceindex.LangTypeScript},
			{Path: "src/routes", Role: sourceindex.RoleHTTPSurface, Language: sourceindex.LangTypeScript},
			{Path: "src", Role: sourceindex.RoleEntrypoint, Language: sourceindex.LangTypeScript},
			{Path: "scripts", Role: sourceindex.RoleEntrypoint, Language: sourceindex.LangTypeScript},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
			"typescript:src/jobs": ts("src/jobs", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkTsyringe: {Names: []string{"container"}, Fields: map[string][]string{"container": {"resolve"}}},
			}),
			"typescript:src/routes": ts("src/routes", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkNestJS: {Names: []string{"Controller", "Get"}},
			}),
			"typescript:scripts": ts("scripts", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkTsyringe: {Names: []string{"container"}, Fields: map[string][]string{"container": {"resolve"}}},
			}),
			"typescript:src": ts("src", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkNestJS: {Names: []string{"NestFactory"}, Fields: map[string][]string{"NestFactory": {"create"}, "INestApplication": {"get"}}},
			}),
		}},
	}
	g := assemblygraph.FromHarvest(h)
	type want struct {
		containerCase, reason string
		wrongWay              bool
	}
	wants := map[string]want{
		"src__jobs__typescript:tsyringe": {assemblygraph.CaseLocator, "adapter calls container.resolve on a container it did not wire", true},
		"src__typescript:@nestjs":        {containerCase: assemblygraph.CaseRoot},
		"scripts__typescript:tsyringe":   {containerCase: assemblygraph.CaseRoot},
	}
	external := 0
	for _, n := range g.Nodes {
		if n.External {
			external++
		}
	}
	if external != 2 {
		t.Fatalf("external nodes = %d, want tsyringe and @nestjs: %+v", external, g.Nodes)
	}
	for _, e := range g.Edges {
		w, ok := wants[e.ID]
		if !ok {
			t.Errorf("unexpected edge %s", e.ID)
			continue
		}
		delete(wants, e.ID)
		if got := (want{e.ContainerCase, e.WrongWayReason, e.WrongWay}); got != w {
			t.Errorf("%s: got %+v, want %+v", e.ID, got, w)
		}
	}
	if len(wants) > 0 {
		t.Fatalf("missing edges %v in %+v", wants, g.Edges)
	}
}

// A Python service that looks a service up on an injector it was handed is
// a locator and wrong-way; an entrypoint doing the same is the composition
// root. A FastAPI import with no Depends, and a Flask import of g alone, get
// no edge, while Flask's current_app is a locator.
func TestFromHarvest_pythonFrameworkNodes(t *testing.T) {
	t.Parallel()
	py := func(path string, uses map[string]sourceindex.ImportUse) sourceindex.PackageEvidence {
		return sourceindex.PackageEvidence{Path: path, Language: sourceindex.LangPython, FrameworkUses: uses}
	}
	lookup := sourceindex.ImportUse{
		Names: []string{"Injector"}, Types: []string{"Injector"},
		Fields: map[string][]string{"Injector": {"get"}},
	}
	h := evidence.Result{
		Graph: map[string][]string{"shop/jobs": {}, "shop/main": {}, "shop/server": {}, "shop/views": {}, "shop/cups": {}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			{Path: "shop/jobs", Role: sourceindex.RoleAdapter, Language: sourceindex.LangPython},
			{Path: "shop/main", Role: sourceindex.RoleEntrypoint, Language: sourceindex.LangPython},
			{Path: "shop/server", Role: sourceindex.RoleHTTPSurface, Language: sourceindex.LangPython},
			{Path: "shop/views", Role: sourceindex.RoleHTTPSurface, Language: sourceindex.LangPython},
			{Path: "shop/cups", Role: sourceindex.RoleHTTPSurface, Language: sourceindex.LangPython},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
			"python:shop/jobs": py("shop/jobs", map[string]sourceindex.ImportUse{sourceindex.FrameworkInjector: lookup}),
			"python:shop/main": py("shop/main", map[string]sourceindex.ImportUse{sourceindex.FrameworkInjector: lookup}),
			"python:shop/server": py("shop/server", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkFastAPI: {Names: []string{"FastAPI"}},
			}),
			"python:shop/views": py("shop/views", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkFlask: {Names: []string{"current_app"}, Fields: map[string][]string{"current_app": {"extensions"}}},
			}),
			"python:shop/cups": py("shop/cups", map[string]sourceindex.ImportUse{
				sourceindex.FrameworkFlask: {Names: []string{"g"}},
			}),
		}},
	}
	g := assemblygraph.FromHarvest(h)
	type want struct {
		containerCase, reason string
		wrongWay              bool
	}
	wants := map[string]want{
		"shop__jobs__python:injector": {assemblygraph.CaseLocator, "adapter calls Injector.get on a container it did not wire", true},
		"shop__main__python:injector": {containerCase: assemblygraph.CaseRoot},
		"shop__views__python:flask":   {assemblygraph.CaseLocator, "server calls current_app.extensions on a container it did not wire", true},
	}
	for _, e := range g.Edges {
		w, ok := wants[e.ID]
		if !ok {
			t.Errorf("unexpected edge %s", e.ID)
			continue
		}
		delete(wants, e.ID)
		if got := (want{e.ContainerCase, e.WrongWayReason, e.WrongWay}); got != w {
			t.Errorf("%s: got %+v, want %+v", e.ID, got, w)
		}
	}
	if len(wants) > 0 {
		t.Fatalf("missing edges %v in %+v", wants, g.Edges)
	}
}

func TestJudgePyFrameworkUse(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		framework string
		use       sourceindex.ImportUse
		want      string
	}{
		"injector created": {sourceindex.FrameworkInjector, sourceindex.ImportUse{
			Names: []string{"Injector"}, Fields: map[string][]string{"Injector": {"get"}},
		}, assemblygraph.CaseRoot},
		"injector module": {sourceindex.FrameworkInjector, sourceindex.ImportUse{Names: []string{"Module", "provider"}}, assemblygraph.CaseRoot},
		"binder.bind": {sourceindex.FrameworkInjector, sourceindex.ImportUse{
			Names: []string{"Binder"}, Types: []string{"Binder"}, Fields: map[string][]string{"Binder": {"bind"}},
		}, assemblygraph.CaseRoot},
		"inject":         {sourceindex.FrameworkInjector, sourceindex.ImportUse{Names: []string{"inject", "singleton"}}, assemblygraph.CaseParameter},
		"injector types": {sourceindex.FrameworkInjector, sourceindex.ImportUse{Names: []string{"Injector"}, Types: []string{"Injector"}}, assemblygraph.CaseParameter},
		"punq register": {sourceindex.FrameworkPunq, sourceindex.ImportUse{
			Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"register"}},
		}, assemblygraph.CaseRoot},
		"punq resolve": {sourceindex.FrameworkPunq, sourceindex.ImportUse{
			Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"resolve"}},
		}, assemblygraph.CaseLocator},
		"lagom subscript store": {sourceindex.FrameworkLagom, sourceindex.ImportUse{
			Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"__setitem__"}},
		}, assemblygraph.CaseRoot},
		"lagom subscript read": {sourceindex.FrameworkLagom, sourceindex.ImportUse{
			Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"__getitem__"}},
		}, assemblygraph.CaseLocator},
		"lagom injectable": {sourceindex.FrameworkLagom, sourceindex.ImportUse{Names: []string{"injectable"}}, assemblygraph.CaseParameter},
		"di providers": {sourceindex.FrameworkDependencyInjector, sourceindex.ImportUse{
			Names: []string{"containers", "providers"}, Fields: map[string][]string{"containers": {"DeclarativeContainer"}, "providers": {"Factory"}},
		}, assemblygraph.CaseRoot},
		"di marker":       {sourceindex.FrameworkDependencyInjector, sourceindex.ImportUse{Names: []string{"Provide", "inject"}}, assemblygraph.CaseParameter},
		"fastapi depends": {sourceindex.FrameworkFastAPI, sourceindex.ImportUse{Names: []string{"APIRouter", "Depends"}}, assemblygraph.CaseParameter},
		"flask app":       {sourceindex.FrameworkFlask, sourceindex.ImportUse{Names: []string{"current_app"}}, assemblygraph.CaseLocator},
		"unrelated name":  {sourceindex.FrameworkPunq, sourceindex.ImportUse{Names: []string{"MissingDependencyError"}}, ""},
	} {
		if got := assemblygraph.JudgePyFrameworkUseForTest(tc.framework, tc.use); got != tc.want {
			t.Errorf("%s: case %q, want %q", name, got, tc.want)
		}
	}
}
