package sourceindex

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func writeTSTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["package.json"] = `{"name": "shop"}`
	for name, src := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestBuildTypeScript_usesByPlace(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		src  string
		want ImportUse
	}{
		"bound of a generic arrow function": {
			"import { Db } from '../db'\nexport const f = <T extends Db>(a: T) => a\n",
			ImportUse{Names: []string{"Db"}, Types: []string{"Db"}},
		},
		"label in a tuple is no variable": {
			"import { Db } from '../db'\nexport type A = [db: Db]\nexport const f = (db: { rows: number }) => db.rows\n",
			ImportUse{Names: []string{"Db"}, Types: []string{"Db"}},
		},
		"field read through a parameter": {
			"import { Db } from '../db'\nexport const f = (db: Db) => db.rows\n",
			ImportUse{Names: []string{"Db"}, Types: []string{"Db"}, Fields: map[string][]string{"Db": {"rows"}}},
		},
		"field read through a constructor's parameter": {
			"import { Db } from '../db'\nexport class A { constructor(private db: Db) {} f() { return this.db.rows } }\n",
			ImportUse{Names: []string{"Db"}, Types: []string{"Db"}, Fields: map[string][]string{"Db": {"rows"}}},
		},
		"typeof a value": {
			"import { db } from '../db'\nexport type A = typeof db\n",
			ImportUse{Names: []string{"db"}, Types: []string{"db"}},
		},
		"default of a parameter taken apart": {
			"import { db } from '../db'\nexport function f({ a = db }: { a?: unknown }) { return a }\n",
			ImportUse{Names: []string{"db"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := writeTSTree(t, map[string]string{"db/db.ts": "export const db = 1\n", "db/index.ts": "", "api/api.ts": c.src})
			index, _, err := BuildTypeScript(root)
			if err != nil {
				t.Fatal(err)
			}
			if got := index.Packages["api"].ImportUses["db"]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("uses = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestBuildTypeScript_exportedNames(t *testing.T) {
	t.Parallel()
	root := writeTSTree(t, map[string]string{"api/api.ts": strings.Join([]string{
		"export declare const elsewhere: string",
		"export const here = 1, make = () => { const inner = 2; return inner }",
		"export function load(a: string): void",
		"export function load(a: unknown) { class Local { run() {} } return new Local() }",
		"export abstract class Shop { abstract open(): void; 'close-up' = () => {}; items = { count() {} } }",
		"export default class { hidden() {} }",
		"const own = 1",
	}, "\n") + "\n"})
	index, _, err := BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	api := index.Packages["api"]
	for _, c := range []struct {
		what      string
		got, want []string
	}{
		{"declarations", api.ExportedDecls, []string{"Shop", "elsewhere", "here"}},
		{"functions", api.ExportedFuncs, []string{"load", "make"}},
		{"methods", api.ExportedMethods, []string{"Shop.'close-up'", "Shop.count", "Shop.items", "Shop.open"}},
		{"variables", api.ExportedVars, []string{"here"}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.what, c.got, c.want)
		}
	}
}
