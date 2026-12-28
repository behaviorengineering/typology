package meaning_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// Every name must lead to the declaration that Go's own parser links it to.
func TestGoReader_linksNamesLikeGoParser(t *testing.T) {
	t.Parallel()
	if names := compareNameLinks(t, filepath.Join("..", "..")); names < 10000 {
		t.Fatalf("compared %d names, want the whole repository", names)
	}
}

func compareNameLinks(t *testing.T, root string) int {
	t.Helper()
	reader, names := meaning.NewGoReader(), 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		want, ok := goParserLinks(path, src)
		if !ok {
			return nil // broken on purpose, so there is nothing to compare with.
		}
		file, err := reader.Read(src)
		if err != nil {
			return err
		}
		if !file.Incomplete {
			names += compareFileLinks(t, path, file, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func compareFileLinks(t *testing.T, path string, file *meaning.File, want map[int]int) int {
	t.Helper()
	names, keys, topLevel := 0, map[*meaning.Name]bool{}, map[meaning.Node]bool{}
	for _, decl := range file.Decls {
		topLevel[decl] = true
	}
	check := func(n *meaning.Name) {
		names++
		have := -1
		if n.Decl != nil {
			have = n.Decl.Source().Start
		}
		decl, ok := want[n.Start]
		if decl == -1 && keys[n] && topLevel[n.Decl] {
			// Go's parser gives up on a key such as limit in T{limit: 1} when
			// limit is declared further down: it may be a field's name.
			return
		}
		if !ok || decl != have {
			t.Errorf("%s:%d: %s is declared at %d, want %d (known %t)", path, n.FirstLine, n.Text, have, decl, ok)
		}
	}
	for _, decl := range file.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			switch v := n.(type) {
			case *meaning.Pair:
				if key, ok := v.Key.(*meaning.Name); ok {
					keys[key] = true
				}
			case *meaning.Name:
				check(v)
			case *meaning.Type:
				if v.Package != nil {
					check(v.Package)
				}
			}
			return true
		})
	}
	return names
}

// goParserLinks maps the offset of each identifier to the offset of its
// declaration, or to -1 when the file does not declare it.
func goParserLinks(path string, src []byte) (map[int]int, bool) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, false
	}
	base := fset.File(parsed.FileStart).Base()
	links := map[int]int{}
	ast.Inspect(parsed, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			links[int(id.Pos())-base] = -1
			if id.Obj != nil {
				if decl, ok := id.Obj.Decl.(ast.Node); ok {
					links[int(id.Pos())-base] = int(decl.Pos()) - base
				}
			}
		}
		return true
	})
	return links, true
}
