package sourceindex_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestBuildTypeScript_tinyRoles(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "typescript_tiny")
	idx, graph, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Packages) == 0 {
		t.Fatal("expected typescript packages")
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	byPath := map[string]sourceindex.RoleNode{}
	for _, n := range topo.Packages {
		byPath[n.Path] = n
		if n.Language != sourceindex.LangTypeScript {
			t.Fatalf("%s language=%q want typescript", n.Path, n.Language)
		}
	}
	board := byPath["src/appboard"]
	if board.Role != sourceindex.RoleDTO {
		t.Fatalf("appboard role=%q want dto evidence=%v packages=%v graph=%v", board.Role, board.Evidence, idx.Packages, graph)
	}
	boardEv := idx.Packages["src/appboard"]
	if !containsString(boardEv.ExportedDecls, "Row") {
		t.Fatalf("appboard ExportedDecls=%v want Row", boardEv.ExportedDecls)
	}
	server := byPath["src/appserver"]
	if server.Role != sourceindex.RoleHTTPSurface {
		t.Fatalf("appserver role=%q want server evidence=%v ev=%v", server.Role, server.Evidence, idx.Packages["src/appserver"])
	}
	serverEv := idx.Packages["src/appserver"]
	if !containsString(serverEv.ExportedFuncs, "serve") {
		t.Fatalf("appserver ExportedFuncs=%v want serve", serverEv.ExportedFuncs)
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

func TestHarvest_typescriptTinyWritesLanguage(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "typescript_tiny")
	h, err := evidence.Harvest(evidence.HarvestOptions{RepoRoot: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !h.HasTS {
		t.Fatal("expected HasTS")
	}
	if h.HasGo || h.HasPy {
		t.Fatalf("HasGo=%v HasPy=%v", h.HasGo, h.HasPy)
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
	if !strings.Contains(text, "language: typescript") {
		t.Fatalf("expected language: typescript in roles:\n%s", text)
	}
	if !strings.Contains(text, "role: dto") {
		t.Fatalf("expected dto:\n%s", text)
	}
	if !strings.Contains(text, "role: server") {
		t.Fatalf("expected server:\n%s", text)
	}
	rlm, err := os.ReadFile(filepath.Join(dir, "package_rlm_context.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rlm), "### Exported bodies") {
		t.Fatalf("index RLM must not embed bodies:\n%s", rlm)
	}
	detail := sourceindex.FormatPackageRLMContextForPathFromRepo(h.Index, h.Topo, "src/appserver", repo)
	if !strings.Contains(detail, "function serve(): express.Express") {
		t.Fatalf("inspect should load full serve body:\n%s", detail)
	}
	if _, ok := h.Index.Packages["typescript:src/appboard"]; !ok {
		t.Fatalf("harvest keys should include language, got %v", h.Index.Packages)
	}
}

func TestBuildTypeScript_mapGetIsNotHTTP(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"util"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "kv", "map.ts"), "export function read(m: Map<string, string>, k: string): string | undefined {\n  return m.get(k)\n}\n")
	idx, _, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	ev := idx.Packages["src/kv"]
	if ev.ImportsNetHTTP || ev.HTTPRouteRegister {
		t.Fatalf("Map.get must not be HTTP: %+v", ev)
	}
	topo := sourceindex.BuildRoleTopology(idx, nil)
	for _, n := range topo.Packages {
		if n.Path == "src/kv" && n.Role == sourceindex.RoleHTTPSurface {
			t.Fatalf("src/kv role=server")
		}
	}
}

func TestBuildTypeScript_resolvesNPMPackageName(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "packages", "core", "package.json"), `{"name":"@theia/core"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "packages", "core", "src", "index.ts"), "export const token = 1\n")
	mustWriteTS(t, filepath.Join(root, "packages", "app", "package.json"), `{"name":"@theia/app"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "packages", "app", "src", "index.ts"), "import { token } from \"@theia/core/lib/common\"\nexport function boot(): number { return token }\n")
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.Packages["packages/app/src"]; !ok {
		t.Fatalf("packages=%v", idx.Packages)
	}
	found := false
	for _, to := range graph["packages/app/src"] {
		if to == "packages/core/src" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected app/src -> core/src via @theia/core, graph=%v", graph)
	}
}

func TestBuildTypeScript_emptyRoot(t *testing.T) {
	t.Parallel()
	_, _, err := sourceindex.BuildTypeScript("")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestBuildTypeScript_skipsNodeModulesAndTests(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"skip-test"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "lib", "index.ts"), "export const n = 1\n")
	mustWriteTS(t, filepath.Join(root, "node_modules", "dep", "index.ts"), "export const skipped = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "lib", "index.test.ts"), "export const testOnly = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "lib", "index.spec.ts"), "export const specOnly = 1\n")

	idx, _, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	for path, ev := range idx.Packages {
		if strings.Contains(path, "node_modules") {
			t.Fatalf("harvested node_modules package %q", path)
		}
		for _, f := range ev.Files {
			if strings.Contains(f, ".test.") || strings.Contains(f, ".spec.") {
				t.Fatalf("harvested test file %q in %q", f, path)
			}
		}
	}
	if _, ok := idx.Packages["src/lib"]; !ok {
		t.Fatalf("expected src/lib, got %v", idx.Packages)
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func mustWriteTS(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildTypeScript_importsIntoSkippedFoldersGetNoEdge(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"shop"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "app", "generated", "client.ts"), "export const client = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "app", "generated", "index.ts"), "export * from \"./client\"\n")
	mustWriteTS(t, filepath.Join(root, "src", "app", "build.ts"), "export const built = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "app", "index.ts"),
		"import { client } from \"./generated/client\"\n"+
			"import * as api from \"./generated\"\n"+
			"import { built } from \"./build\"\n"+
			"export const app = client + built + api.client\n")
	mustWriteTS(t, filepath.Join(root, "src", "orders", "orders.ts"),
		"import { client } from \"../app/generated/client\"\n"+
			"import { old } from \"../dist/legacy\"\n"+
			"export const order = client + old\n")
	mustWriteTS(t, filepath.Join(root, "src", "billing", "billing.ts"),
		"import { app } from \"../app\"\n"+
			"export const bill = app\n")
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := graph["src/orders"]; len(got) != 0 {
		t.Fatalf("orders edges = %v, want none: generated and dist must not climb to src/app or src", got)
	}
	if got := graph["src/billing"]; len(got) != 1 || got[0] != "src/app" {
		t.Fatalf("billing edges = %v, want the plain import of src/app", got)
	}
	if got := graph["src/app"]; len(got) != 0 {
		t.Fatalf("app edges = %v, want none: its imports point into generated or at itself", got)
	}
	for pkg, want := range map[string]int{"src/app": 2, "src/orders": 2} {
		if got := idx.Packages[pkg].SkippedFolderImports; got != want {
			t.Errorf("%s SkippedFolderImports = %d, want %d", pkg, got, want)
		}
	}
}

func TestBuildTypeScript_resolvesTSConfigPathsAndBaseURL(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"shop"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "tsconfig.base.json"), `{
  // shared aliases
  "compilerOptions": {"baseUrl": ".", "paths": {"@shop/orders": ["libs/orders/src/index.ts"], "~/*": ["apps/web/src/*"],},},
}`)
	mustWriteTS(t, filepath.Join(root, "apps", "web", "tsconfig.json"), `{"extends": "../../tsconfig.base.json"}`)
	mustWriteTS(t, filepath.Join(root, "libs", "orders", "src", "index.ts"), "export const orders = 1\n")
	mustWriteTS(t, filepath.Join(root, "libs", "billing", "index.ts"), "export const billing = 1\n")
	mustWriteTS(t, filepath.Join(root, "apps", "web", "src", "api", "generated", "client.ts"), "export const client = 1\n")
	mustWriteTS(t, filepath.Join(root, "apps", "web", "src", "ui", "page.ts"),
		"import { orders } from \"@shop/orders\"\n"+
			"import { billing } from \"libs/billing\"\n"+
			"import { client } from \"~/api/generated/client\"\n"+
			"import { gone } from \"~/missing/thing\"\n"+
			"import { other } from \"@/elsewhere\"\n"+
			"import { z } from \"zod\"\n"+
			"export const page = orders + billing + client + gone + other + z\n")
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	got := graph["apps/web/src/ui"]
	want := []string{"libs/billing", "libs/orders/src"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("page edges = %v, want %v (paths, then baseUrl)", got, want)
	}
	ev := idx.Packages["apps/web/src/ui"]
	if ev.SkippedFolderImports != 1 {
		t.Errorf("SkippedFolderImports = %d, want 1: ~/api/generated points into a skipped folder", ev.SkippedFolderImports)
	}
	if ev.UnresolvedAliasImports != 2 {
		t.Errorf("UnresolvedAliasImports = %d, want 2: ~/missing matched paths, @/ is alias-shaped", ev.UnresolvedAliasImports)
	}
}

func TestBuildTypeScript_onlyTopLevelDeclarationsAreExports(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"shop"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "orders", "orders.ts"), `export function placeOrder(id: string): string {
  const total = 1
  function audit(): void {}
  audit()
  return id + total
}

export class OrderBook {
  add(): number {
    const count = 2
    return count
  }
}

export const label = (): string => {
  const prefix = "order"
  return prefix
}

const hidden = 3
export namespace Orders {
  export const visible = hidden
  const internal = 4
}
`)
	idx, _, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	ev := idx.Packages["src/orders"]
	for _, local := range []string{"total", "audit", "count", "prefix", "hidden", "internal"} {
		if containsString(ev.ExportedDecls, local) || containsString(ev.ExportedFuncs, local) {
			t.Errorf("%s is local but was exported: decls=%v funcs=%v", local, ev.ExportedDecls, ev.ExportedFuncs)
		}
	}
	for _, name := range []string{"placeOrder", "label"} {
		if !containsString(ev.ExportedFuncs, name) {
			t.Errorf("ExportedFuncs = %v, want %s", ev.ExportedFuncs, name)
		}
	}
	for _, name := range []string{"OrderBook", "visible"} {
		if !containsString(ev.ExportedDecls, name) {
			t.Errorf("ExportedDecls = %v, want %s", ev.ExportedDecls, name)
		}
	}
	if !containsString(ev.ExportedMethods, "OrderBook.add") {
		t.Errorf("ExportedMethods = %v, want OrderBook.add through its class", ev.ExportedMethods)
	}
}

func TestBuildTypeScript_entrypoints(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"),
		`{"name":"shop","main":"./src/lib/util.ts","bin":{"shop":"./src/tool/cli.js","built":"./dist/run.js"},"scripts":{"start":"node src/scripts/seed.ts"}}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "server", "main.ts"),
		"declare const NestFactory: { create(m: unknown): Promise<{ listen(p: number): Promise<void> }> }\n"+
			"declare const AppModule: unknown\n"+
			"async function bootstrap(): Promise<void> {\n  const app = await NestFactory.create(AppModule)\n  await app.listen(3000)\n}\n"+
			"bootstrap()\n")
	mustWriteTS(t, filepath.Join(root, "src", "cli", "index.ts"), "async function main(): Promise<void> {}\nmain().catch(() => process.exit(1))\n")
	mustWriteTS(t, filepath.Join(root, "src", "worker", "index.ts"), "async function start(): Promise<void> {}\nvoid start()\n")
	mustWriteTS(t, filepath.Join(root, "src", "esm", "index.ts"),
		"declare const NestFactory: { create(m: unknown): Promise<unknown> }\nawait NestFactory.create({})\n")
	mustWriteTS(t, filepath.Join(root, "src", "tool", "cli.ts"), "export const tool = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "lib", "util.ts"),
		"export function main(): void {}\nexport function later(): void {\n  run()\n}\nfunction run(): void {}\nexport const ok = check()\nfunction check(): boolean { return true }\n")
	mustWriteTS(t, filepath.Join(root, "src", "scripts", "seed.ts"), "export const seed = 1\n")
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]bool{
		"src/server":  true,
		"src/cli":     true,
		"src/worker":  true,
		"src/esm":     true,
		"src/tool":    true,
		"src/lib":     false,
		"src/scripts": false,
	} {
		if got := idx.Packages[pkg].HasMain; got != want {
			t.Errorf("%s HasMain = %v, want %v", pkg, got, want)
		}
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)
	for _, n := range topo.Packages {
		if n.Path == "src/server" && n.Role != sourceindex.RoleEntrypoint {
			t.Errorf("src/server role = %q, want entrypoint", n.Role)
		}
	}
}

func TestBuildTypeScript_relativeImportsOfMissingFilesGetNoEdge(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"shop"}`+"\n")
	mustWriteTS(t, filepath.Join(root, "src", "main.ts"), "export const app = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "orders", "model.ts"), "export const model = 1\n")
	mustWriteTS(t, filepath.Join(root, "src", "orders", "service", "service.ts"),
		"import { Order } from \"../../@codegen/order.model\"\n"+
			"import { model } from \"../model.js\"\n"+
			"import { old } from \"../../../dist/old\"\n"+
			"import { keys } from \"../keys.generated\"\n"+
			"export const service = model + old + Order + keys\n")
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := graph["src/orders/service"]; len(got) != 1 || got[0] != "src/orders" {
		t.Fatalf("service edges = %v, want only src/orders: the missing @codegen folder must not climb to src, and the missing keys file still belongs to src/orders", got)
	}
	ev := idx.Packages["src/orders/service"]
	if ev.UnresolvedRelativeImports != 1 || ev.SkippedFolderImports != 1 {
		t.Fatalf("unresolved relative = %d, skipped = %d; want 1 and 1", ev.UnresolvedRelativeImports, ev.SkippedFolderImports)
	}
}
