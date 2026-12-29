package meaning

import (
	"strconv"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
)

// literal lowers a written value, or returns nil for any other node.
func (l *tsLowering) literal(n *gts.Node) Node {
	kind := LiteralString
	switch n.Type(l.lang) {
	case tsStringNode:
		return l.str(n)
	case "string_fragment", "jsx_text", "regex":
	case "number":
		kind = LiteralNumber
	case "true", "false":
		kind = LiteralBool
	case "null", "undefined":
		kind = LiteralNull
	default:
		// `text` can hold expressions, so it is a Group of its text and those.
		return nil
	}
	return &Literal{Span: l.span(n), Kind: kind, Value: l.text(n)}
}

func (l *tsLowering) str(n *gts.Node) *Literal {
	out := &Literal{Span: l.span(n)}
	var b strings.Builder
	for i := range n.ChildCount() {
		switch c := n.Child(i); c.Type(l.lang) {
		case "escape_sequence":
			b.WriteString(tsUnescape(l.text(c)))
		case "string_fragment":
			b.WriteString(l.text(c))
		}
	}
	out.Value = b.String()
	return out
}

// tsUnescape resolves one escape, such as \n or \u{1F600}.
func tsUnescape(esc string) string {
	body := strings.TrimPrefix(esc, `\`)
	if body == "" {
		return ""
	}
	switch body[0] {
	case 'n':
		return "\n"
	case 't':
		return "\t"
	case 'r':
		return "\r"
	case 'b':
		return "\b"
	case 'f':
		return "\f"
	case 'v':
		return "\v"
	case '0':
		return "\x00"
	case '\n', '\r':
		// A backslash at the end of a line carries the string on.
		return ""
	case 'x', 'u':
		code, err := strconv.ParseInt(strings.Trim(body[1:], "{}"), 16, 32)
		if err != nil {
			return esc
		}
		return string(rune(code))
	}
	return body
}

// operation lowers what computes a value from others, and returns nil for any
// other node.
func (l *tsLowering) operation(n *gts.Node) Node {
	o := &Operation{Span: l.span(n)}
	switch n.Type(l.lang) {
	case "as_expression", "satisfies_expression", "non_null_expression":
		a := &Assertion{Span: o.Span}
		parts := l.nodes(n)
		if len(parts) > 0 {
			a.Value = parts[0]
		}
		if len(parts) > 1 {
			a.Type = parts[1]
		}
		return a
	case "type_assertion":
		a := &Assertion{Span: o.Span}
		for _, c := range l.named(n) {
			if c.Type(l.lang) == tsTypeArguments {
				if types := l.nodes(c); len(types) == 1 {
					a.Type = types[0]
				}
				continue
			}
			a.Value = l.node(c)
		}
		return a
	case "instantiation_expression":
		i := &Index{Span: o.Span, At: l.nodes(l.field(n, tsTypeArguments))}
		if parts := l.named(n); len(parts) > 0 {
			i.Of = l.node(parts[0])
		}
		return i
	case grammarUnary, "binary_expression":
		o.Op = l.text(l.field(n, tsOperator))
	case "augmented_assignment_expression", "update_expression":
		o.Op, o.Stores = l.text(l.field(n, tsOperator)), true
	case "await_expression":
		o.Op = "await"
	case "yield_expression":
		o.Op = "yield"
	case "ternary_expression":
		o.Op = "?:"
	default:
		return nil
	}
	o.Operands = l.nodes(n)
	return o
}
