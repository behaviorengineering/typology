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
