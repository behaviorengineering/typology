package meaning_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// sketch writes a node as a short line, so a test can state a whole shape.
func sketch(n meaning.Node) string {
	switch v := n.(type) {
	case nil:
		return "-"
	case *meaning.Import:
		out := "import " + strings.Repeat(".", v.Level) + v.Path
		if v.Alias {
			out += " as " + v.Name
		}
		for _, m := range v.Members {
			out += " " + m.Name + ">" + m.Local
		}
		return out
	case *meaning.Func:
		return fmt.Sprintf("func %s(%s)%s %s@%s", v.Name, sketchParams(v.Params), sketchParams(v.Results), sketch(v.Body), sketchAll(v.Decorators))
	case *meaning.Lambda:
		return fmt.Sprintf("lambda(%s) %s", sketchParams(v.Params), sketch(v.Body))
	case *meaning.TypeDef:
		if v.Body == nil {
			return fmt.Sprintf("type %s[%s] = %s", v.Name, sketchParams(v.TypeParams), sketch(v.Type))
		}
		return fmt.Sprintf("class %s[%s](%s) %s@%s", v.Name, sketchParams(v.TypeParams), sketchAll(v.Bases), sketch(v.Body), sketchAll(v.Decorators))
	case *meaning.Call:
		return fmt.Sprintf("%s(%s)", sketch(v.Callee), sketchAll(v.Args))
	case *meaning.Member:
		return sketch(v.Of) + "." + v.Name
	case *meaning.Name:
		return v.Text
	case *meaning.Literal:
		if v.Kind == meaning.LiteralString {
			return fmt.Sprintf("%q", v.Value)
		}
		return fmt.Sprintf("%d:%s", v.Kind, v.Value)
	case *meaning.Assign:
		kind := "="
		if v.Each {
			kind = "in"
		}
		return fmt.Sprintf("{%s:%s %s %s}", sketchAll(v.Targets), sketch(v.Type), kind, sketchAll(v.Values))
	case *meaning.Return:
		return "return " + sketchAll(v.Values)
	case *meaning.Switch:
		out := "switch " + sketch(v.On)
		for _, c := range v.Cases {
			out += " " + sketch(c)
		}
		return out
	case *meaning.Case:
		return fmt.Sprintf("case(%s){%s}", sketchAll(v.Values), sketchAll(v.Body))
	case *meaning.Collection:
		return "[" + sketchAll(v.Items) + "]"
	case *meaning.Pair:
		return sketch(v.Key) + ":" + sketch(v.Value)
	case *meaning.Index:
		return fmt.Sprintf("%s[%s]", sketch(v.Of), sketchAll(v.At))
	case *meaning.Operation:
		return fmt.Sprintf("<%s stores=%t %s>", v.Op, v.Stores, sketchAll(v.Operands))
	case *meaning.Spread:
		return "*" + sketch(v.Of)
	case *meaning.Outer:
		return fmt.Sprintf("outer %v module=%t", v.Names, v.Module)
	case *meaning.Group:
		if v == nil {
			return "-"
		}
		if v.Block {
			return "{" + sketchAll(v.Inner) + "}"
		}
		return "(" + sketchAll(v.Inner) + ")"
	}
	return fmt.Sprintf("%T", n)
}

func sketchAll(nodes []meaning.Node) string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, sketch(n))
	}
	return strings.Join(out, ", ")
}

func sketchParams(params []*meaning.Param) string {
	out := make([]string, 0, len(params))
	for _, p := range params {
		text := strings.Join(p.Names, " ") + ":" + sketch(p.Type)
		if p.Rest {
			text = "*" + text
		}
		if p.Default != nil {
			text += "=" + sketch(p.Default)
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func TestPythonReader_shapes(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"imports":            {"import a.b, c as d", "import a.b, import c as d"},
		"import from":        {"from ..m import (x as y, z)", "import ..m x>y z>z"},
		"import siblings":    {"from . import *", "import . *>*"},
		"future import":      {"from __future__ import annotations", "import __future__ annotations>annotations"},
		"function":           {"@app.get('/x', k=1)\nasync def f(a, /, b: int, *args: T, c: 'R' = 3, d=4, **kw) -> X:\n    return a, b", `func f(a:-, b:int, *args:T, c:"R"=2:3, d:-=2:4, *kw:-):X {return [a, b]}@app.get("/x", k:2:1)`},
		"class":              {"@d\nclass C[T: int](B, metaclass=M):\n    x: int = 3\n    def m(self): pass", "class C[T:int](B, metaclass:M) {{x:int = 2:3}, func m(self:-) {()}@}@d"},
		"type alias":         {"type L[T] = list[T]", "type L[T:-] = list[T]"},
		"chained targets":    {"a = b.c = d", "{a, b.c:- = d}"},
		"unpacked targets":   {"a, *b = c", "{[a, *b]:- = c}"},
		"bracketed target":   {"(a) = 1", "{a:- = 2:1}"},
		"bare annotation":    {"a: Callable[[A], B] | None", "{a:<| stores=false Callable[[A], B], 4:None> = }"},
		"assign and add":     {"a += 1", "<+= stores=true a, 2:1>"},
		"value in passing":   {"(n := 3)", "({n:- = 2:3})"},
		"if":                 {"if __name__ == 'x': a\nelif b:\n    c\nelse: d", `switch - case(<== stores=false __name__, "x">){a} case(b){c} case(){d}`},
		"match":              {"match a:\n    case 1 if y: b\n    case _: c", "switch a case(2:1, (y)){b} case(()){c}"},
		"for":                {"for i, j in g(): a\nelse: b", "({[i, j]:- in g()}, {a}, {b})"},
		"while":              {"while a: b", "(a, {b})"},
		"with":               {"with a() as b, c: d", "((({b:- = a()}), (c)), {d})"},
		"try":                {"try: a\nexcept (E, F) as e: b\nexcept: c\nelse: d\nfinally: e", "({a}, case({e:- = [E, F]}){b}, case(){c}, {d}, {e})"},
		"comprehension":      {"[a for b in c if d]", "(a, {b:- in c}, (d))"},
		"lone comprehension": {"f(a for a in b)", "f((a, {a:- in b}))"},
		"call":               {"f(*a, k=1, **b)", "f(*a, k:2:1, *b)"},
		"subscript":          {"a[1:2, b]", "a[(2:1, 2:2), b]"},
		"compare chain":      {"a < b is not c", "<< is not stores=false a, b, c>"},
		"lambda":             {"lambda a, b=1: a", "lambda(a:-, b:-=2:1) (a)"},
		"global":             {"global a, b\nnonlocal c", "outer [a b] module=true, outer [c] module=false"},
		"dictionary":         {"{**a, 'k': b}", `[*a, "k":b]`},
		"joined strings":     {`"a\n" r'\n' '\x41\u00e9\q'`, `"a\n\\nAé\\q"`},
		"bytes":              {`b"a"`, "5:a"},
		"format string":      {`f"a{b!r:>{w}}"`, `("a", b, w)`},
		"format with name":   {`f"{a = }"`, "(a)"},
		"comments":           {"f(a,  # one\n  b)  # two", "f(a, b)"},
		"line carried on":    {"a = b + \\\n  c", "{a:- = <+ stores=false b, c>}"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, err := meaning.NewPythonReader().Read([]byte(c.src + "\n"))
			if err != nil {
				t.Fatal(err)
			}
			if got := sketchAll(f.Decls); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestPythonReader_spansAndImports(t *testing.T) {
	t.Parallel()
	src := "import a\n\n@d\ndef f():\n    from b import c\n    return c\n"
	f, err := meaning.NewPythonReader().Read([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Imports) != 2 || f.Imports[1].Path != "b" {
		t.Fatalf("imports = %+v, want the one inside the function too", f.Imports)
	}
	fn, ok := f.Decls[1].(*meaning.Func)
	if !ok || fn.FirstLine != 4 || fn.LastLine != 6 {
		t.Fatalf("function = %+v, want lines 4 to 6, without its decorator", f.Decls[1])
	}
}

func TestPythonReader_rejectsBrokenSource(t *testing.T) {
	t.Parallel()
	reader := meaning.NewPythonReader()
	f, err := reader.Read([]byte("def f(:\n    pass\n"))
	if err == nil || f != nil && !f.Incomplete {
		t.Fatalf("file = %+v, err = %v, want an error and an incomplete file", f, err)
	}
	// One bad file must not spoil the next.
	if _, err := reader.Read([]byte("a = 1\n")); err != nil {
		t.Fatal(err)
	}
}
