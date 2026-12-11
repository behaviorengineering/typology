package tsrepo_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/tsrepo"
)

func TestStripJSONC_keepsStringsAndDropsCommentsAndTrailingCommas(t *testing.T) {
	t.Parallel()
	src := `{
  // line comment
  "compilerOptions": { /* block */
    "paths": { "@app/*": ["src/*"], "a//b": ["x/*y"], }, // after
  },
}`
	var got map[string]map[string]map[string][]string
	if err := json.Unmarshal(tsrepo.StripJSONC([]byte(src)), &got); err != nil {
		t.Fatalf("stripped text does not parse: %v\n%s", err, tsrepo.StripJSONC([]byte(src)))
	}
	want := map[string][]string{"@app/*": {"src/*"}, "a//b": {"x/*y"}}
	if !reflect.DeepEqual(got["compilerOptions"]["paths"], want) {
		t.Fatalf("paths = %v, want %v", got["compilerOptions"]["paths"], want)
	}
}

func TestReadPathAliases_followsExtendsInsideTheRepo(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "tsconfig.base.json"), `{
  // shared by every app
  "compilerOptions": {"baseUrl": ".", "paths": {"@shop/orders": ["libs/orders/src/index.ts"],},},
}`)
	mustWrite(t, filepath.Join(repo, "apps", "web", "tsconfig.json"), `{"extends": ["@tsconfig/node20/tsconfig.json", "../../tsconfig.base"]}`)
	got, err := tsrepo.ReadPathAliases(repo, filepath.Join(repo, "apps", "web", "tsconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != repo || got.PathsBase != repo {
		t.Fatalf("base = %q, paths base = %q, want the repo root", got.BaseURL, got.PathsBase)
	}
	targets, ok := got.Match("@shop/orders")
	if !ok || len(targets) != 1 || targets[0] != filepath.Join(repo, "libs", "orders", "src", "index.ts") {
		t.Fatalf("Match = %v, %v", targets, ok)
	}
}

func TestReadPathAliases_childReplacesParentAndPathsUseTheirOwnFolder(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "tsconfig.base.json"), `{"compilerOptions": {"paths": {"@old/*": ["old/*"]}}}`)
	mustWrite(t, filepath.Join(repo, "apps", "api", "tsconfig.json"), `{"extends": "../../tsconfig.base.json", "compilerOptions": {"paths": {"@lib/*": ["src/lib/*"]}}}`)
	got, err := tsrepo.ReadPathAliases(repo, filepath.Join(repo, "apps", "api", "tsconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Match("@old/x"); ok {
		t.Fatal("the child's paths must replace the parent's")
	}
	targets, ok := got.Match("@lib/db/store.js")
	if !ok || targets[0] != filepath.Join(repo, "apps", "api", "src", "lib", "db", "store.js") {
		t.Fatalf("Match = %v, %v; without baseUrl, targets resolve from the declaring config", targets, ok)
	}
}

func TestReadPathAliases_ignoresExtendsOutsideTheRepoAndNpmNames(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	mustWrite(t, filepath.Join(parent, "tsconfig.json"), `{"compilerOptions": {"baseUrl": "."}}`)
	mustWrite(t, filepath.Join(repo, "tsconfig.json"), `{"extends": "../tsconfig.json"}`)
	mustWrite(t, filepath.Join(repo, "app", "tsconfig.json"), `{"extends": "@company/tsconfig/base.json"}`)
	for _, cfg := range []string{filepath.Join(repo, "tsconfig.json"), filepath.Join(repo, "app", "tsconfig.json")} {
		got, err := tsrepo.ReadPathAliases(repo, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Empty() {
			t.Fatalf("%s: aliases = %+v, want none", cfg, got)
		}
	}
}

func TestReadPathAliases_stopsOnACycle(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	mustWrite(t, filepath.Join(repo, "a.json"), `{"extends": "./b.json"}`)
	mustWrite(t, filepath.Join(repo, "b.json"), `{"extends": "./a.json", "compilerOptions": {"baseUrl": "src"}}`)
	got, err := tsrepo.ReadPathAliases(repo, filepath.Join(repo, "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != filepath.Join(repo, "src") {
		t.Fatalf("base = %q", got.BaseURL)
	}
}

func TestPathAliases_MatchPicksExactThenLongestPrefix(t *testing.T) {
	t.Parallel()
	a := tsrepo.PathAliases{PathsBase: "/r", Paths: map[string][]string{
		"*":           {"types/*"},
		"@app/*":      {"src/*"},
		"@app/ui/*":   {"ui/src/*", "ui/legacy/*"},
		"@app/config": {"config/index.ts"},
		"#gen/*.json": {"gen/*.ts"},
	}}
	cases := map[string][]string{
		"@app/config":    {"/r/config/index.ts"},
		"@app/ui/button": {"/r/ui/src/button", "/r/ui/legacy/button"},
		"@app/orders":    {"/r/src/orders"},
		"#gen/api.json":  {"/r/gen/api.ts"},
		"lodash":         {"/r/types/lodash"},
	}
	for spec, want := range cases {
		got, ok := a.Match(spec)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("Match(%q) = %v, %v; want %v", spec, got, ok, want)
		}
	}
	if _, ok := (tsrepo.PathAliases{Paths: map[string][]string{"@app/*": {"src/*"}}}).Match("lodash"); ok {
		t.Error("lodash must not match @app/*")
	}
}
