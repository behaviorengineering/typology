package meaning_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// The tree must hold the same facts as Go's own parser finds in real files:
// this repository's code, tests and fixtures.
func TestGoReader_matchesGoParser(t *testing.T) {
	t.Parallel()
	if files := compareWithGoParser(t, filepath.Join("..", "..")); files < 100 {
		t.Fatalf("compared %d files, want the whole repository", files)
	}
}

// compareWithGoParser reads every Go file under root both ways and returns how
// many it compared. Files that Go's parser rejects are left out.
func compareWithGoParser(t *testing.T, root string) int {
	t.Helper()
	reader := meaning.NewGoReader()
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil //nolint:nilerr // broken on purpose, so there is nothing to compare with.
		}
		files++
		got, err := reader.Read(src)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		if got.Incomplete {
			t.Errorf("%s: marked incomplete", path)
		}
		want := astFacts(fset, parsed)
		have := treeFacts(got)
		for _, diff := range []struct {
			label string
			a, b  []string
		}{{"missing", want, have}, {"extra", have, want}} {
			for _, fact := range diff.a {
				if _, ok := slices.BinarySearch(diff.b, fact); !ok {
					t.Errorf("%s: %s %s", path, diff.label, fact)
				}
			}
		}
		if len(want) != len(have) {
			t.Errorf("%s: %d facts, want %d", path, len(have), len(want))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// treeFacts lists what the tree says, one line for each fact, sorted.
func treeFacts(f *meaning.File) []string {
	facts := []string{fmt.Sprintf("file %s generated=%t", f.Package, f.Generated)}
	add := func(s meaning.Span, format string, args ...any) {
		facts = append(facts, fmt.Sprintf("%d:%d ", s.Start, s.End)+fmt.Sprintf(format, args...))
	}
	for _, imp := range f.Imports {
		facts = append(facts, fmt.Sprintf("import %s alias=%t", imp.Path, imp.Alias))
	}
	params := func(list []*meaning.Param) string {
		var out []string
		for _, p := range list {
			typ, _ := p.Type.(*meaning.Type)
			out = append(out, fmt.Sprintf("%v %s rest=%t", p.Names, treeType(typ), p.Rest))
		}
		return strings.Join(out, ", ")
	}
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			switch v := n.(type) {
			case *meaning.Func:
				add(v.Span, "func %s lines=%d body=%t method=%t (%s) (%s)", v.Name, v.Lines(), v.Body != nil, v.Receiver != nil, params(v.Params), params(v.Results))
			case *meaning.Lambda:
				add(v.Span, "lambda lines=%d (%s) (%s)", v.Lines(), params(v.Params), params(v.Results))
			case *meaning.Call:
				name, member := v.CalleeName()
				if len(v.TypeArgs) > 0 {
					name, member = "", false
				}
				add(v.Span, "call %q member=%t args=%d", name, member, len(v.Args))
			case *meaning.Literal:
				if v.Kind == meaning.LiteralString {
					add(v.Span, "string %q", v.Value)
				}
			case *meaning.Field:
				typ, _ := v.Type.(*meaning.Type)
				facts = append(facts, fmt.Sprintf("field %d %v %s", v.Start, v.Names, treeType(typ)))
			}
			return true
		})
	}
	slices.Sort(facts)
	return facts
}

func treeType(t *meaning.Type) string {
	if t == nil {
		return "none"
	}
	star := ""
	if target := t.Deref(); target != t {
		star, t = "*", target
	}
	if t.Form != meaning.FormNamed {
		return star + "other"
	}
	return fmt.Sprintf("%s%s|%s generic=%t", star, t.From, t.Name, len(t.Inner) > 0)
}

// astFacts lists the same facts from Go's own syntax tree.
func astFacts(fset *token.FileSet, f *ast.File) []string {
	facts := []string{fmt.Sprintf("file %s generated=%t", f.Name.Name, ast.IsGenerated(f))}
	base := fset.File(f.FileStart).Base()
	add := func(n ast.Node, format string, args ...any) {
		facts = append(facts, fmt.Sprintf("%d:%d ", int(n.Pos())-base, int(n.End())-base)+fmt.Sprintf(format, args...))
	}
	lines := func(n ast.Node) int {
		return fset.PositionFor(n.End(), false).Line - fset.PositionFor(n.Pos(), false).Line + 1
	}
	imports := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := meaning.GoImportName(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = p
		facts = append(facts, fmt.Sprintf("import %s alias=%t", p, imp.Name != nil))
	}
	params := func(list *ast.FieldList) string {
		var out []string
		if list != nil {
			for _, p := range list.List {
				typ := p.Type
				rest, isRest := typ.(*ast.Ellipsis)
				if isRest {
					typ = rest.Elt
				}
				out = append(out, fmt.Sprintf("%v %s rest=%t", identNames(p.Names), astType(typ, imports), isRest))
			}
		}
		return strings.Join(out, ", ")
	}
	interfaceMethods := map[*ast.FuncType]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.InterfaceType:
			for _, m := range v.Methods.List {
				if typ, ok := m.Type.(*ast.FuncType); ok && len(m.Names) == 1 {
					interfaceMethods[typ] = true
					add(m, "func %s lines=%d body=false method=false (%s) (%s)", m.Names[0].Name, lines(m), params(typ.Params), params(typ.Results))
				}
			}
		case *ast.FuncDecl:
			// The declaration's own position leaves out its doc comment.
			add(v, "func %s lines=%d body=%t method=%t (%s) (%s)", v.Name.Name, lines(v), v.Body != nil, v.Recv != nil, params(v.Type.Params), params(v.Type.Results))
		case *ast.FuncLit:
			add(v, "lambda lines=%d (%s) (%s)", lines(v), params(v.Type.Params), params(v.Type.Results))
		case *ast.CallExpr:
			name, member := "", false
			switch fn := ast.Unparen(v.Fun).(type) {
			case *ast.SelectorExpr:
				name, member = fn.Sel.Name, true
			case *ast.Ident:
				name = fn.Name
			}
			add(v, "call %q member=%t args=%d", name, member, len(v.Args))
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				value, _ := strconv.Unquote(v.Value)
				add(v, "string %q", value)
			}
		case *ast.StructType:
			for _, field := range v.Fields.List {
				facts = append(facts, fmt.Sprintf("field %d %v %s", int(field.Pos())-base, identNames(field.Names), astType(field.Type, imports)))
			}
		}
		return true
	})
	slices.Sort(facts)
	return facts
}

func identNames(ids []*ast.Ident) []string {
	var out []string
	for _, id := range ids {
		out = append(out, id.Name)
	}
	return out
}

func astType(expr ast.Expr, imports map[string]string) string {
	star, generic := "", false
	expr = ast.Unparen(expr)
	if ptr, ok := expr.(*ast.StarExpr); ok {
		star, expr = "*", ast.Unparen(ptr.X)
	}
	switch v := expr.(type) {
	case *ast.IndexExpr:
		expr, generic = v.X, true
	case *ast.IndexListExpr:
		expr, generic = v.X, true
	}
	switch v := expr.(type) {
	case *ast.Ident:
		return fmt.Sprintf("%s|%s generic=%t", star, v.Name, generic)
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			return fmt.Sprintf("%s%s|%s generic=%t", star, imports[id.Name], v.Sel.Name, generic)
		}
	}
	return star + "other"
}
