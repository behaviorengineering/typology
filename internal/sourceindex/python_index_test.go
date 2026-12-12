package sourceindex_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuildPython_tinyRoles(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_tiny")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) == 0 {
		t.Fatal("expected python packages")
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	byPath := map[string]sourceindex.RoleNode{}
	for _, n := range topo.Packages {
		byPath[n.Path] = n
		if n.Language != sourceindex.LangPython {
			t.Fatalf("%s language=%q want python", n.Path, n.Language)
		}
	}
	board := byPath["src/appboard"]
	if board.Role != sourceindex.RoleDTO {
		t.Fatalf("appboard role=%q want dto evidence=%v", board.Role, board.Evidence)
	}
	server := byPath["src/appserver"]
	if server.Role != sourceindex.RoleHTTPSurface {
		t.Fatalf("appserver role=%q want server evidence=%v", server.Role, server.Evidence)
	}
	foundFill := false
	for _, e := range topo.Edges {
		if e.Kind == sourceindex.EdgeFillsDTO && e.From == "src/appserver" && e.To == "src/appboard" {
			foundFill = true
		}
	}
	if !foundFill {
		t.Fatalf("expected fills_dto edge appserver -> appboard; edges=%v graph=%v", topo.Edges, graph)
	}
}

func TestHarvest_pythonTinyWritesLanguage(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_tiny")
	h, err := evidence.Harvest(evidence.HarvestOptions{RepoRoot: repo})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rolesOut := filepath.Join(dir, "package_roles.yaml")
	if err := evidence.WriteFiles(h, filepath.Join(dir, "package_contracts.md"), rolesOut, filepath.Join(dir, "package_rlm_context.md")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(rolesOut)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "language: python") {
		t.Fatalf("expected language: python in roles:\n%s", text)
	}
	if !strings.Contains(text, "role: dto") {
		t.Fatalf("expected dto:\n%s", text)
	}
	if !strings.Contains(text, "role: server") {
		t.Fatalf("expected server:\n%s", text)
	}
}

func TestBuildRoleTopology_tinyModule_setsLanguageGo(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "tiny-module")
	h, err := evidence.Harvest(evidence.HarvestOptions{RepoRoot: repo})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range h.Topo.Packages {
		if n.Language != sourceindex.LangGo {
			t.Fatalf("%s language=%q want go", n.Path, n.Language)
		}
	}
}

// TestBuildPython_importsInEveryBlock checks that imports under
// TYPE_CHECKING, in try, in a function, in async with and in a match case
// all make edges, and that a file the parser rejects is counted.
func TestBuildPython_importsInEveryBlock(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_imports")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"src/audit", "src/billing", "src/ledger", "src/mailer", "src/tracker"}
	got := graph["src/catalog"]
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("catalog imports=%v want %v", got, want)
	}
	broken := idx.Packages["src/broken"]
	if broken.ParseFailures != 1 {
		t.Fatalf("broken parseFailures=%d want 1", broken.ParseFailures)
	}
	if len(broken.Files) != 2 {
		t.Fatalf("broken files=%v want both files kept", broken.Files)
	}
	if n := idx.Packages["src/catalog"].ParseFailures; n != 0 {
		t.Fatalf("catalog parseFailures=%d want 0", n)
	}
}

// TestBuildPython_fullModuleNames checks that packages are named from their
// own project, or its src folder, and that an import lands on the longest
// package its dotted name matches.
func TestBuildPython_fullModuleNames(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_names")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"backend/shop":             "shop",
		"backend/shop/container":   "shop.container",
		"backend/shop/forms":       "shop.forms",
		"libs/pricing/src/pricing": "pricing",
	} {
		if got := idx.Packages[path].Name; got != want {
			t.Fatalf("%s name=%q want %q", path, got, want)
		}
	}
	for from, want := range map[string][]string{
		"backend/shop/orders":  {"backend/shop/container", "libs/pricing/src/pricing"},
		"backend/shop/billing": {"backend/shop/orders"},
	} {
		if got := graph[from]; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s imports=%v want %v", from, got, want)
		}
	}
}

// TestBuildPython_relativeImports checks that relative imports resolve from
// the importing package, not as top-level names, and that an import that
// climbs above the top-level package is counted.
func TestBuildPython_relativeImports(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_relative")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string][]string{
		"shop/orders":      {"shop/container"},
		"shop/orders/deep": {"shop/billing"},
		"shop/billing":     {"shop/orders"},
	} {
		if got := graph[from]; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s imports=%v want %v", from, got, want)
		}
	}
	if n := idx.Packages["shop/billing"].UnresolvedRelativeImports; n != 1 {
		t.Fatalf("billing unresolvedRelativeImports=%d want 1", n)
	}
	if n := idx.Packages["shop/orders"].UnresolvedRelativeImports; n != 0 {
		t.Fatalf("orders unresolvedRelativeImports=%d want 0", n)
	}
}

func TestBuildPython_topLevelDeclarations(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_decls")
	idx, _, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	pkg := idx.Packages["kitchen"]
	for name, want := range map[string][]string{
		"exportedDecls":   {"Basket", "Larder", "backoff", "container", "fast_json", "logger", "retries", "shelf_limit", "timeout"},
		"exportedFuncs":   {"restock", "stock"},
		"exportedMethods": {"Larder.open_door"},
	} {
		got := map[string][]string{
			"exportedDecls":   pkg.ExportedDecls,
			"exportedFuncs":   pkg.ExportedFuncs,
			"exportedMethods": pkg.ExportedMethods,
		}[name]
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s=%v want %v", name, got, want)
		}
	}
	for name, want := range map[string]string{"container": "Injector", "logger": "logging.getLogger"} {
		if got := pkg.DeclCalls[name]; got != want {
			t.Fatalf("declCalls[%s]=%q want %q", name, got, want)
		}
	}
	if _, ok := pkg.DeclCalls["timeout"]; ok {
		t.Fatalf("declCalls has timeout, which is bound to a literal: %v", pkg.DeclCalls)
	}
}

func TestBuildPython_dunderMainFile(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_main")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, n := range sourceindex.BuildRoleTopology(idx, graph).Packages {
		roles[n.Path] = n.Role
	}
	for path, want := range map[string]struct {
		hasMain bool
		role    string
	}{
		"greenhouse/watering": {true, sourceindex.RoleEntrypoint},
		"greenhouse/kiosk":    {true, sourceindex.RoleEntrypoint},
		"greenhouse/web":      {false, sourceindex.RoleHTTPSurface},
	} {
		if got := idx.Packages[path].HasMain; got != want.hasMain {
			t.Fatalf("%s hasMain=%v want %v", path, got, want.hasMain)
		}
		if got := roles[path]; got != want.role {
			t.Fatalf("%s role=%q want %q", path, got, want.role)
		}
	}
}

// TestBuildPython_serverFromServingCode checks that a Python package is a
// server only when it builds an app or router and registers routes, not when
// it merely imports a web framework or uses a decorator named like a route.
func TestBuildPython_serverFromServingCode(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "python_servers")
	idx, graph, err := sourceindex.BuildPython(repo)
	if err != nil {
		t.Fatal(err)
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	byPath := map[string]sourceindex.RoleNode{}
	for _, n := range topo.Packages {
		byPath[n.Path] = n
	}
	cases := []struct {
		path   string
		server bool
	}{
		{path: "src/storefront", server: true},
		{path: "src/orders_api", server: true},
		{path: "src/settings", server: false},
		{path: "src/hooks", server: false},
	}
	for _, c := range cases {
		n, ok := byPath[c.path]
		if !ok {
			t.Fatalf("%s missing from topology", c.path)
		}
		if got := n.Role == sourceindex.RoleHTTPSurface; got != c.server {
			t.Errorf("%s role=%q evidence=%v, want server=%t", c.path, n.Role, n.Evidence, c.server)
		}
	}
	if ev := idx.Packages["src/settings"]; !ev.ImportsHTTPFramework || ev.HTTPFrameworkRoute {
		t.Errorf("settings importsHttpFramework=%t httpFrameworkRoute=%t, want true and false", ev.ImportsHTTPFramework, ev.HTTPFrameworkRoute)
	}
	if ev := idx.Packages["src/hooks"]; ev.HTTPFrameworkRoute {
		t.Error("hooks httpFrameworkRoute=true, want false without a web framework import")
	}
}
