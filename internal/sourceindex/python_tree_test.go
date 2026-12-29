package sourceindex

import (
	"slices"
	"strings"
	"testing"
)

// A reader that trips over one line loses the whole file, so these are lines
// from real projects that an earlier reader could not get past.
func TestBuildPython_readsWholeFiles(t *testing.T) {
	t.Parallel()
	root := writePyTree(t, map[string]string{
		"pyproject.toml":      "[project]\nname = \"shop\"\n",
		"shop/__init__.py":    "",
		"shop/db/__init__.py": "class Db: ...\n",
		"shop/api/__init__.py": strings.Join([]string{
			"from shop.db import Db",
			"pick = find(match=1, type=2)",
			"part = rows[1:2, last]",
			"big = 0xFFFFFFFFFFFFFFFF",
			"kept = [y for x in rows if (y := x)]",
			`note = f"bad {pick = } and {part=}"`,
			`quoted = re.compile(r"['\"][^'\"]*['\"]$")`,
			"least = -9223372036854775808",
			"async def rows_of(r): return [row async for row in r.load()]",
			"def handle(db: Db) -> None: ...",
		}, "\n") + "\n",
	})
	index, graph, err := BuildPython(root)
	if err != nil {
		t.Fatal(err)
	}
	api := index.Packages["shop/api"]
	if api.ParseFailures != 0 {
		t.Fatalf("parse failures = %d", api.ParseFailures)
	}
	if want := []string{"big", "kept", "least", "note", "part", "pick", "quoted"}; !slices.Equal(api.ExportedDecls, want) {
		t.Errorf("exported = %v, want %v", api.ExportedDecls, want)
	}
	if !slices.Equal(graph["shop/api"], []string{"shop/db"}) {
		t.Errorf("imports = %v, want shop/db", graph["shop/api"])
	}
}

func TestBuildPython_keepsTheUsualValueOfATry(t *testing.T) {
	t.Parallel()
	root := writePyTree(t, map[string]string{
		"pyproject.toml":   "[project]\nname = \"shop\"\n",
		"shop/__init__.py": "try:\n    import lexer\nexcept ImportError:\n    LEXER = Missing()\nelse:\n    LEXER = Python()\n",
	})
	index, _, err := BuildPython(root)
	if err != nil {
		t.Fatal(err)
	}
	shop := index.Packages["shop"]
	if got := shop.DeclCalls["LEXER"]; got != "Python" {
		t.Errorf("LEXER is made by %q, want Python", got)
	}
	if len(shop.ExportedBodies) != 1 || !strings.Contains(shop.ExportedBodies[0].Source, "Python()") {
		t.Errorf("bodies = %+v, want the one from the else branch", shop.ExportedBodies)
	}
}
