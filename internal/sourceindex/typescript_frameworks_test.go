package sourceindex_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// The kitchen fixture imports @nestjs/core and @nestjs/common, which merge
// into one NestJS record, and declares one @Module with providers and
// imports and one with controllers only.
func TestBuildTypeScript_frameworkUses(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "locator", "typescript", "kitchen")
	idx, _, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	pantry := idx.Packages["src/pantry"].FrameworkUses
	want := map[string]sourceindex.ImportUse{sourceindex.FrameworkNestJS: {
		Names:  []string{"Injectable", "ModuleRef"},
		Types:  []string{"ModuleRef"},
		Fields: map[string][]string{"ModuleRef": {"get"}},
	}}
	if !reflect.DeepEqual(pantry, want) {
		t.Errorf("pantry FrameworkUses = %#v, want %#v", pantry, want)
	}
	for path, wiring := range map[string]bool{"src/kitchen": true, "src/tables": false, "src/oven": false} {
		if got := idx.Packages[path].NestModuleWiring; got != wiring {
			t.Errorf("%s NestModuleWiring = %v, want %v", path, got, wiring)
		}
	}
	if got := idx.Packages["src/menu"].FrameworkUses[sourceindex.FrameworkNestJS].Names; !reflect.DeepEqual(got, []string{"Controller", "Get", "NotFoundException"}) {
		t.Errorf("menu NestJS names = %v", got)
	}
}

// A package whose only imports are frameworks still gets a graph node, so the
// assembly graph can draw its framework edge.
func TestBuildTypeScript_frameworkOnlyPackageKeepsNode(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	files := map[string]string{
		"package.json":        "{\n  \"name\": \"harbour\",\n  \"private\": true\n}\n",
		"tsconfig.json":       "{\n  \"compilerOptions\": {\"strict\": true, \"noEmit\": true, \"experimentalDecorators\": true}\n}\n",
		"src/berths/index.ts": "export const berths = 3;\n",
		"src/harbourmaster/index.ts": "import { Injectable, ModuleRef } from '@nestjs/core';\n\n" +
			"@Injectable()\nexport class Harbourmaster {\n  constructor(private readonly refs: ModuleRef) {}\n\n" +
			"  pilot(): unknown {\n    return this.refs.get('Pilot');\n  }\n}\n",
	}
	for rel, body := range files {
		path := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	idx, graph, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.Packages["src/harbourmaster"].FrameworkUses[sourceindex.FrameworkNestJS]; !ok {
		t.Fatalf("harbourmaster FrameworkUses = %#v, want a NestJS use", idx.Packages["src/harbourmaster"].FrameworkUses)
	}
	if _, ok := graph["src/harbourmaster"]; !ok {
		t.Error("graph has no entry for src/harbourmaster")
	}
	if _, ok := graph["src/berths"]; ok {
		t.Error("graph has an entry for src/berths, which imports nothing")
	}
}
