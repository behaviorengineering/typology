package meaning_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

func TestGoReader_statements(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"a, b := 1, x":                         "Assign[declares 2=2]",
		"a.b = <-c":                            "Assign[1=1] Member Channel",
		"a += 1":                               "",
		"for i, v := range x {}":               "Assign[declares each 2=1]",
		"for i = range x {}":                   "Assign[each 1=1]",
		"return 1, &a":                         "Return[2] Pointer[address]",
		"go f()":                               "Background Call",
		"defer f()":                            "Call",
		"c <- *p":                              "Channel Pointer",
		"select { case v := <-c: default: }":   "Channel Case[0] Assign[declares 1=1] Channel Case[0]",
		"switch a { case 1, 2: f(); default:}": "Switch[2] Case[2] Call Case[0]",
		"switch v := x.(type) { case T: }":     "Switch[1] Assign[declares 1=1] Assertion Case[1] Type",
		"_ = x.(T)":                            "Assign[1=1] Assertion Type",
		"_ = T{a: {1}, 2}":                     "Assign[1=1] Collection[2] Type Pair Collection[1]",
		"_ = []T{}; _ = map[K]V{}; _ = [2]T{}": "Assign[1=1] Collection[0] Type[list] Type Assign[1=1] Collection[0] Type[map] Type Type Assign[1=1] Collection[0] Type Type",
	} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			file, err := meaning.NewGoReader().Read([]byte("package p\n\nfunc f() {\n" + src + "\n}\n"))
			if err != nil || file.Incomplete {
				t.Fatalf("incomplete %t, error %v", file.Incomplete, err)
			}
			if got := shapes(file.Decls[0].(*meaning.Func).Body); got != want { //nolint:errcheck // a panic is a failure.
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// shapes lists the shapes inside a body, without names, literals and groups.
func shapes(body *meaning.Group) string {
	var out []string
	meaning.Walk(body, func(n meaning.Node) bool {
		name := strings.TrimPrefix(fmt.Sprintf("%T", n), "*meaning.")
		detail := ""
		switch v := n.(type) {
		case *meaning.Name, *meaning.Literal, *meaning.Group:
			return true
		case *meaning.Assign:
			detail = fmt.Sprintf("%d=%d", len(v.Targets), len(v.Values))
			if v.Each {
				detail = "each " + detail
			}
			if v.Declares {
				detail = "declares " + detail
			}
		case *meaning.Return:
			detail = fmt.Sprint(len(v.Values))
		case *meaning.Switch:
			detail = fmt.Sprint(len(v.Cases))
		case *meaning.Case:
			detail = fmt.Sprint(len(v.Values))
		case *meaning.Collection:
			detail = fmt.Sprint(len(v.Items))
		case *meaning.Pointer:
			if v.Address {
				detail = "address"
			}
		case *meaning.Type:
			detail = map[meaning.Form]string{meaning.FormList: "list", meaning.FormMap: "map"}[v.Form]
		}
		if detail != "" {
			name += "[" + detail + "]"
		}
		out = append(out, name)
		return true
	})
	return strings.Join(out, " ")
}

func TestGoReader_comments(t *testing.T) {
	t.Parallel()
	const src = `// Header.

// Package p
// does it.
package p // trailing

// Far.

// Near.
var A = 1 // after A
// Under A.
var B int

var (
	// In a group.
	C int

	D int
)

// Types.
type (
	E int
	F int
)
`
	file, err := meaning.NewGoReader().Read([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	doc := func(s meaning.Span) []string {
		if c := file.Doc(s); c != nil {
			return c.Texts
		}
		return nil
	}
	if got := doc(file.Clause); !slices.Equal(got, []string{"// Package p", "// does it."}) {
		t.Errorf("package doc = %q", got)
	}
	want := map[string]string{"A": "// Near.", "B": "// Under A.", "C": "// In a group.", "D": "", "E": "// Types.", "F": "// Types."}
	for _, decl := range file.Decls {
		name, span := "", meaning.Span{}
		switch d := decl.(type) {
		case *meaning.ValueDef:
			name, span = d.Names[0], d.Span
		case *meaning.TypeDef:
			name, span = d.Name, d.Statement
		}
		if got := strings.Join(doc(span), "|"); got != want[name] {
			t.Errorf("doc of %s = %q, want %q", name, got, want[name])
		}
	}
}
