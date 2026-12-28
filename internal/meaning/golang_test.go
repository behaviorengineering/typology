package meaning_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

func readGo(t *testing.T, src string) *meaning.File {
	t.Helper()
	f, err := meaning.NewGoReader().Read([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// find returns every node of one shape below the file's definitions.
func find[T meaning.Node](f *meaning.File) []T {
	var out []T
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			if v, ok := n.(T); ok {
				out = append(out, v)
			}
			return true
		})
	}
	return out
}

func one[T meaning.Node](t *testing.T, f *meaning.File) T {
	t.Helper()
	all := find[T](f)
	if len(all) != 1 {
		t.Fatalf("found %d nodes, want 1", len(all))
	}
	return all[0]
}

func TestGoReader_imports(t *testing.T) {
	t.Parallel()
	f := readGo(t, `package p

import "embed"

import (
	web "net/http"
	"example.com/go-mill/v2"
	"gopkg.in/yaml.v3"
	. "fmt"
	_ "time/tzdata"
)
`)
	var got []string
	for _, imp := range f.Imports {
		got = append(got, imp.Name+"="+imp.Path)
	}
	want := []string{"embed=embed", "web=net/http", "mill=example.com/go-mill/v2", "yaml=gopkg.in/yaml.v3", ".=fmt", "_=time/tzdata"}
	if !slices.Equal(got, want) {
		t.Errorf("imports = %v, want %v", got, want)
	}
	if f.Package != "p" || f.Imports[0].Alias || !f.Imports[1].Alias || f.Imports[1].FirstLine != 6 {
		t.Errorf("file = %+v, second import = %+v", f, f.Imports[1])
	}
}

func TestGoReader_parameterTypes(t *testing.T) {
	t.Parallel()
	f := readGo(t, "package p\n\nimport web \"net/http\"\n\nfunc (s *S) f(w web.ResponseWriter, a, b *web.Request, rest ...int) (err error) { return nil }\n")
	fn := one[*meaning.Func](t, f)
	if fn.Name != "f" || fn.Receiver == nil || len(fn.Params) != 3 || len(fn.Results) != 1 || fn.Body == nil {
		t.Fatalf("func = %+v", fn)
	}
	request := fn.Params[1]
	typ, ok := request.Type.(*meaning.Type)
	if !ok || typ.Form != meaning.FormPointer || !slices.Equal(request.Names, []string{"a", "b"}) {
		t.Fatalf("second parameter = %+v", request)
	}
	if target := typ.Deref(); target.From != "net/http" || target.Name != "Request" || target.Deref() != target {
		t.Errorf("behind the pointer = %+v", target)
	}
	if !fn.Params[2].Rest || request.Rest {
		t.Error("only the last parameter takes the rest of the arguments")
	}
}

func TestGoReader_calls(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]struct {
		name            string
		member          bool
		args, typeArgs  int
		from, firstText string
	}{
		"web.Handle(\"a\\x2f\", h)":  {"Handle", true, 2, 0, "net/http", "a/"},
		"s.mux.Handle(`/b`, h)":      {"Handle", true, 2, 0, "", "/b"},
		"run()":                      {"run", false, 0, 0, "", ""},
		"(run)(1)":                   {"run", false, 1, 0, "", "1"},
		"run(1, /* note */ xs...)":   {"run", false, 2, 0, "", "1"},
		"run[int](1)":                {"run", false, 1, 1, "", "1"},
		"web.Run[int, string](1, 2)": {"Run", true, 2, 2, "net/http", "1"},
		"web.Run[int, string](1)":    {"Run", true, 1, 2, "net/http", "1"},
		"[]byte(\"x\")":              {"", false, 1, 0, "", "x"},
	} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			f := readGo(t, "package p\n\nimport web \"net/http\"\n\nfunc f() { "+src+" }\n")
			call := one[*meaning.Call](t, f)
			name, member := call.CalleeName()
			if name != want.name || member != want.member || len(call.Args) != want.args || len(call.TypeArgs) != want.typeArgs {
				t.Errorf("call = %q member=%t args=%d typeArgs=%d, want %+v", name, member, len(call.Args), len(call.TypeArgs), want)
			}
			from := ""
			if m, ok := call.Callee.(*meaning.Member); ok {
				if base, ok := m.Of.(*meaning.Name); ok {
					from = base.From
				}
			}
			if from != want.from {
				t.Errorf("from = %q, want %q", from, want.from)
			}
			if want.firstText != "" {
				if lit, ok := call.Args[0].(*meaning.Literal); !ok || lit.Value != want.firstText {
					t.Errorf("first argument = %+v, want %q", call.Args[0], want.firstText)
				}
			}
		})
	}
}

// The grammar takes the star for part of the type.
func TestGoReader_starBeforeConversion(t *testing.T) {
	t.Parallel()
	src := "package p\n\nvar x = **(**[2]T)(p)\n"
	call := one[*meaning.Call](t, readGo(t, src))
	if got := src[call.Start:call.End]; got != "(**[2]T)(p)" {
		t.Errorf("call = %q", got)
	}
	if ptr, ok := call.Callee.(*meaning.Pointer); !ok || ptr.Address {
		t.Errorf("callee = %+v, want what a pointer points at", call.Callee)
	}
}

func TestGoReader_fields(t *testing.T) {
	t.Parallel()
	f := readGo(t, "package p\n\nimport \"example.com/pb\"\n\ntype S struct {\n\tpb.A\n\t*pb.B `x:\"y\"`\n\tC[int]\n\td, e pb.D\n}\n")
	def := one[*meaning.TypeDef](t, f)
	if rec, ok := def.Type.(*meaning.Type); !ok || def.Name != "S" || rec.Form != meaning.FormRecord {
		t.Fatalf("type = %+v", def)
	}
	var got []string
	for _, field := range find[*meaning.Field](f) {
		typ, ok := field.Type.(*meaning.Type)
		if !ok {
			t.Fatalf("field = %+v", field)
		}
		line := strings.Join(field.Names, ",") + ":" + typ.Deref().From + "." + typ.Deref().Name
		if field.Embedded() {
			line = "embedded" + line
		}
		if field.Tag != nil {
			line += " " + field.Tag.Value
		}
		got = append(got, line)
	}
	want := []string{"embedded:example.com/pb.A", "embedded:example.com/pb.B x:\"y\"", "embedded:.C", "d,e:example.com/pb.D"}
	if !slices.Equal(got, want) {
		t.Errorf("fields = %q, want %q", got, want)
	}
}

func TestGoReader_valuesAndLambdas(t *testing.T) {
	t.Parallel()
	f := readGo(t, "package p\n\nconst (\n\ta, b = 1, 'c'\n)\n\nvar f func(int) = func(n int) {\n\tgo run(true, nil)\n}\n")
	values := find[*meaning.ValueDef](f)
	if len(values) != 2 || !values[0].Constant || len(values[0].Values) != 2 || values[1].Constant || values[1].Type == nil {
		t.Fatalf("values = %+v", values)
	}
	if lambda := one[*meaning.Lambda](t, f); lambda.Lines() != 3 || lambda.FirstLine != 7 || len(lambda.Params) != 1 {
		t.Errorf("lambda = %+v", lambda)
	}
	var kinds []meaning.LiteralKind
	for _, lit := range find[*meaning.Literal](f) {
		kinds = append(kinds, lit.Kind)
	}
	want := []meaning.LiteralKind{meaning.LiteralNumber, meaning.LiteralChar, meaning.LiteralBool, meaning.LiteralNull}
	if !slices.Equal(kinds, want) {
		t.Errorf("literal kinds = %v, want %v", kinds, want)
	}
}

func TestGoReader_generatedHeader(t *testing.T) {
	t.Parallel()
	const header = "// Code generated by mill. DO NOT EDIT."
	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"first line":       {header + "\n\npackage p\n", true},
		"after build tag":  {"//go:build linux\n\n" + header + "\npackage p\n", true},
		"windows newlines": {header + "\r\n\r\npackage p\r\n", true},
		"after package":    {"package p\n\n" + header + "\n", false},
		"other words":      {"// Code generated by hand.\n\npackage p\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := readGo(t, tc.src).Generated; got != tc.want {
				t.Errorf("generated = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestGoReader_brokenSource(t *testing.T) {
	t.Parallel()
	f, err := meaning.NewGoReader().Read([]byte("package p\n\nfunc ok() {}\n\nfunc broken( {\n"))
	if code, _ := terrors.CodeOf(err); code != terrors.CodeInvalid {
		t.Errorf("error = %v, want an invalid one", err)
	}
	if f == nil || !f.Incomplete {
		t.Errorf("file = %+v, want one marked incomplete", f)
	}
	if f := readGo(t, "package p\n"); f.Incomplete {
		t.Error("an empty file is marked incomplete")
	}
}

// The grammar cannot read a method with type parameters of its own, so this
// file goes through Go's parser.
func TestGoReader_validSourceOutsideTheGrammar(t *testing.T) {
	t.Parallel()
	f := readGo(t, "package p\n\nimport \"net/http\"\n\nfunc (r Ref[T]) Map[U any](w http.ResponseWriter) U { return r.at.Load(w) }\n")
	fn := one[*meaning.Func](t, f)
	if f.Incomplete || fn.Name != "Map" || fn.Receiver == nil || len(fn.TypeParams) != 1 {
		t.Errorf("incomplete = %t, func = %+v", f.Incomplete, fn)
	}
	if typ, ok := fn.Params[0].Type.(*meaning.Type); !ok || typ.From != "net/http" || typ.Name != "ResponseWriter" {
		t.Errorf("parameter = %+v", fn.Params[0].Type)
	}
	if name, _ := one[*meaning.Call](t, f).CalleeName(); name != "Load" {
		t.Errorf("call = %q, want Load", name)
	}
}

func TestWalk_skipsPartsWhenToldTo(t *testing.T) {
	t.Parallel()
	f := readGo(t, "package p\n\nfunc f() { g(func() { h() }) }\n")
	calls := 0
	meaning.Walk(f.Decls[0], func(n meaning.Node) bool {
		if _, ok := n.(*meaning.Call); ok {
			calls++
		}
		_, lambda := n.(*meaning.Lambda)
		return !lambda
	})
	if calls != 1 {
		t.Errorf("calls = %d, want only the one outside the lambda", calls)
	}
}
