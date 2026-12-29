package meaning_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

func TestTypeScriptReader_shapes(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"default import":      {"import D, { a as b, type C } from 'x'", "import x default>D a>b C>C(type)"},
		"namespace import":    {"import type * as ns from 'x'", "import x as ns (types)"},
		"side effect import":  {"import 'x'", "import x"},
		"required import":     {"import a = require('x')", "import x as a"},
		"export all":          {"export * from 'x'", "export import x *>*"},
		"export namespace":    {"export * as a from 'x'", "export import x as a"},
		"export from":         {"export { a, type b as c } from 'x'", "export import x a>a b>c(type)"},
		"export names":        {"export { a as b }", "export a>b"},
		"export default":      {"export default a()", "export default a()"},
		"export several":      {"export const a = 1, b = 2", "export {a:- = 2:1}, {b:- = 2:2}"},
		"export elsewhere":    {"export declare const a: T", "export {a:T elsewhere }"},
		"decorated class":     {"@d() export class C<T extends U> extends B<X> implements I, n.J { }", "export class C[T:U](B[X], I, n.J) {}@d()"},
		"class members":       {"class C { @i(T) private a: X = 1; 'b-c' = 2; [k]() {} abstract d(): void; static { e() } }", "class C[]() {field a:X@i(T)=2:1, field 'b-c':-@=2:2, func [k]() {}@, abstract func d():void -@, ({e()})}@"},
		"constructor":         {"class C { constructor(@i(A) private readonly s: S, { p = 1 }: O, ...r: T[]) {} }", `class C[]() {func constructor(keeps s:S@i(A), ["p":{p:- = 2:1}]:O, *r:list<T>) {}@}@`},
		"class value":         {"const a = class B {}", "{a:- = class []() {}@}"},
		"generic arrow":       {"const f = async <T extends U>(a: T, b = 1) => a", "{f:- = lambda[T:U](a:T, b:-=2:1) (a)}"},
		"lone parameter":      {"a(b => { return b.c })", "a(lambda(b:-) {return b.c})"},
		"interface":           {"interface I<T> extends A, n.B<T> { a?: string; b(): void; [k: string]: T }", "type I[T:-](A, n.B<T>) = interface<field a:string@, func b():void -@, map<string, T>>"},
		"type alias":          {"type A = { a: B } | typeof c.d | import('x').E", "type A[] = other<other<record<field a:B@>, typeof<c.d>>, x#E>"},
		"tuple labels":        {"type A = [a: B, c?: D]", "type A[] = other<B, D>"},
		"function type":       {"type A = (a: B) => a is C", "type A[] = other<a:B, :other<C>>"},
		"mapped type":         {"type A = { [K in keyof T]: K }", "type A[] = record<map<other<other<T>>, K>>"},
		"enum":                {"enum E { A, B = f() }", `type E[] = other<"A":-, "B":f()>`},
		"object":              {"({ a, 'b': 1, [c]: 2, ...d, e() {} })", `["a":a, "b":2:1, c:2:2, *d, func e() {}@]`},
		"taken apart":         {"const { a, b: [c], ...d } = e", `{["a":a, "b":[c], *d]:- = e}`},
		"calls":               {"new A(1); a?.b<T>(...c); import('x'); f`a${b}`", `new A(2:1), a.b<T>(*c), import("x"), f(("a", (b)))`},
		"await and void":      {"void a(); await b()", "<void stores=false a()>, <await stores=false b()>"},
		"checked values":      {"a as T; b!; c satisfies U; <V>d; e as const", "(a as T), (b as -), (c as U), (d as V), (e as -)"},
		"if":                  {"if (a) b(); else if (c) { d } else e", "switch - case(a){b()} case(c){d} case(){e}"},
		"switch":              {"switch (a) { case 1: b(); default: c }", "switch a case(2:1){b()} case(){c}"},
		"loop":                {"for (const [a] of b) c()", "({[a]:- in b}, c())"},
		"try":                 {"try { a } catch (e) { b } finally { c }", "({a}, case({e:- = }){b}, ({c}))"},
		"assign and add":      {"a ??= 1; b = c", "<??= stores=true a, 2:1>, {b:- = c}"},
		"escapes":             {`'a\n\x41\u{42}\'\\'`, `"a\nAB'\\"`},
		"namespace":           {"namespace N { export const a = 1 }", "(N, {export {a:- = 2:1}})"},
		"comments":            {"f(a, // one\n  /* two */ b)", "f(a, b)"},
		"await of type calls": {"await f<T>(a)", "<await stores=false f><T>(a)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, err := meaning.NewTypeScriptReader().Read([]byte(c.src+"\n"), false)
			if err != nil {
				t.Fatal(err)
			}
			if f.Incomplete {
				t.Error("the grammar could not read this in full")
			}
			if got := sketchAll(f.Decls); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestTypeScriptReader_jsx(t *testing.T) {
	t.Parallel()
	f, err := meaning.NewTypeScriptReader().Read([]byte("a = <n.B c={d} {...e} f><g>{h}</g></n.B>\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	want := `{a:- = n.B["c":(d), (*e), "f":-, g[(h)]]}`
	if got := sketchAll(f.Decls); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestTypeScriptReader_keepsWhatItCanOfBrokenSource(t *testing.T) {
	t.Parallel()
	reader := meaning.NewTypeScriptReader()
	f, err := reader.Read([]byte("import { a } from 'x'\nconst b = (\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Incomplete || len(f.Imports) != 1 {
		t.Errorf("incomplete = %t, imports = %+v, want an incomplete file with its import", f.Incomplete, f.Imports)
	}
	// One bad file must not spoil the next.
	if f, err := reader.Read([]byte("const a = 1\n"), false); err != nil || f.Incomplete {
		t.Errorf("file = %+v, err = %v, want a whole file", f, err)
	}
}
