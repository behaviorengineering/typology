package meaning

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Both parsers must fill the tree alike, so a rule cannot tell which one read a
// file.
func TestReadWithGoParser_sameTree(t *testing.T) {
	t.Parallel()
	if files := compareParsers(t, filepath.Join("..", "..")); files < 100 {
		t.Fatalf("compared %d files, want the whole repository", files)
	}
}

// These are the forms that the grammar reads in several ways.
func TestReadWithGoParser_sameTreeForSnippets(t *testing.T) {
	t.Parallel()
	reader := NewGoReader()
	for _, code := range []string{
		"var a chan<- chan int; var b <-chan <-chan int; var c chan<- <-chan int; var d chan (<-chan int)",
		"func f(a chan<- chan error, b chan<- <-chan error) {}",
		"var x = make(map[K]*item[V], n)", "func f() { s := &S{index: make(map[K]*item[V], n), n: n} }",
		"func f() { a[b.C][d] = 1; a[b.C][d] = struct{}{}; v := a[b][c].d; v[i]++ }",
		"func f() { a[b](1); a[b](1, 2); a[1](1); a.b[c](1); a.b.c[d](1); a[b.c()](1); a[b, c](); a[b][c](1); (*a[b])(c) }",
		"func f() { switch { case t.For[s.T](): return; case g[*T](a, b, c): } }",
		"func f() { p = new(true); p = new(-1); p = new(T); p = new(a.B); p = new(*T); p = new(g(x)) }",
		"func f() { _ = (*T)(nil); _ = (*T[int])(nil); _ = (*[]string)(o); _ = []byte(s); _ = **(**T)(p) }",
		"func f(v any) { switch v := v.(type) { case nil: case T, *a.B: g(v); default: } }",
		"func f() { select { case <-c: case v, ok := <-c: g(v, ok); case c <- 1: x = 2\n// after\n } }",
		"func f() { l: for i, j := 0, 1; i < j; i++ { continue l }; for range c {}; for ; ; {}; for k, v = range m { goto l } }",
		"type I interface { ~int | *T | a.B[int]; M(x int, y ...string) (n int, err error); a.Face }",
		"type S[K comparable, V any] struct { *a.B `t:\"x\"`; C[int]; d, e [4]func(int) (a.X, error) }",
		"const (\n\ta = iota // one\n\t// two\n\n\t// three\n\tb\n)\n\n/* four */ // five\nvar c, d = 'x', 1i",
	} {
		src := []byte("package p\n\nimport a \"example.com/a/v2\"\n\n" + code + "\n")
		want, err := readWithGoParser(src)
		if err != nil {
			t.Errorf("%s: %v", code, err)
			continue
		}
		if diff := firstTreeDiff(want, reader.readTree(src)); diff != "" {
			t.Errorf("%s: %s", code, diff)
		}
	}
}

// TYPOLOGY_EVIDENCE_REPO names a checkout to compare.
func TestReadWithGoParser_sameTreeInCheckout(t *testing.T) {
	root := os.Getenv("TYPOLOGY_EVIDENCE_REPO")
	if root == "" {
		t.Skip("set TYPOLOGY_EVIDENCE_REPO to compare a checkout")
	}
	t.Logf("compared %d files", compareParsers(t, root))
}

// compareParsers returns how many of the Go files under root it compared:
// those that both parsers can read.
func compareParsers(t *testing.T, root string) int {
	t.Helper()
	var (
		paths = make(chan string)
		files atomic.Int64
		work  sync.WaitGroup
	)
	for range min(4, runtime.GOMAXPROCS(0)) {
		work.Go(func() {
			reader := NewGoReader()
			for path := range paths {
				if compareParsersOn(t, reader, path) {
					files.Add(1)
				}
			}
		})
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ".go" {
			paths <- path
		}
		return err
	})
	close(paths)
	work.Wait()
	if err != nil {
		t.Error(err)
	}
	return int(files.Load())
}

func compareParsersOn(t *testing.T, reader *GoReader, path string) bool {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
		return false
	}
	want, err := readWithGoParser(src)
	if err != nil {
		return false // broken on purpose, so there is nothing to compare with.
	}
	have := reader.readTree(src)
	if have == nil || have.Incomplete {
		t.Logf("%s: only Go's parser can read it", path)
		return false
	}
	if diff := firstTreeDiff(want, have); diff != "" {
		t.Errorf("%s: %s", path, diff)
	}
	return true
}

func firstTreeDiff(want, have *File) string {
	a, b := treeLines(want), treeLines(have)
	for i := range max(len(a), len(b)) {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return fmt.Sprintf("shape %d\n go/parser %s\n grammar   %s", i, x, y)
		}
	}
	return ""
}

// treeLines writes a file's tree as one line for each shape, with every field.
func treeLines(f *File) []string {
	head := *f
	head.Decls, head.Imports, head.Comments = nil, nil, nil
	lines := []string{fmt.Sprintf("%+v", head)}
	for _, imp := range f.Imports {
		lines = append(lines, fmt.Sprintf("import %+v", *imp))
	}
	for _, c := range f.Comments {
		lines = append(lines, fmt.Sprintf("comment %+v", *c))
	}
	var add func(n Node, depth int)
	add = func(n Node, depth int) {
		lines = append(lines, strings.Repeat(" ", depth)+shapeLine(n))
		for _, part := range n.Parts() {
			add(part, depth+1)
		}
	}
	for _, decl := range f.Decls {
		add(decl, 0)
	}
	return lines
}

// shapeLine writes a shape's own fields. Parts follow on lines of their own, so
// a field that holds shapes only says how many.
func shapeLine(n Node) string {
	v := reflect.ValueOf(n).Elem()
	var out strings.Builder
	out.WriteString(v.Type().Name())
	for i := range v.NumField() {
		out.WriteString(" " + v.Type().Field(i).Name + "=")
		if field := v.Field(i); field.Kind() == reflect.Pointer && field.IsNil() {
			continue
		}
		switch field := v.Field(i); value := field.Interface().(type) {
		case Node:
			fmt.Fprintf(&out, "%s%v", reflect.TypeOf(value), value.Source())
		case Span:
			fmt.Fprintf(&out, "%v", value)
		case Signature:
			fmt.Fprintf(&out, "%d,%d", len(value.Params), len(value.Results))
		case []string, string, bool, Form, LiteralKind:
			fmt.Fprintf(&out, "%q", fmt.Sprint(value))
		default:
			if field.Kind() == reflect.Slice {
				fmt.Fprint(&out, field.Len())
			}
		}
	}
	return out.String()
}

func TestGoReader_veryLargeFile(t *testing.T) {
	t.Parallel()
	src := []byte("package p\n\nfunc f() { g(1) }\n" + strings.Repeat("// padding\n", maxGrammarSource/len("// padding\n")+1))
	reader := NewGoReader()
	got, err := reader.Read(src)
	if err != nil || got.Incomplete {
		t.Fatalf("incomplete, err = %v", err)
	}
	if diff := firstTreeDiff(got, reader.readTree(src)); diff != "" {
		t.Error(diff)
	}
	if _, err := reader.Read(append(src, "func broken( {"...)); err == nil {
		t.Error("broken source gave no error")
	}
}
