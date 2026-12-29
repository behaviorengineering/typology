package meaning

import (
	"strconv"
	"strings"
	"unicode/utf8"

	gts "github.com/odvcencio/gotreesitter"
)

// literal lowers a written value, or returns nil for any other node.
func (l *pyLowering) literal(n *gts.Node) Node {
	kind := LiteralNumber
	switch n.Type(l.lang) {
	case "string":
		return l.str(n)
	case "concatenated_string":
		return l.joined(n)
	case "integer", "float":
	case "true", "false":
		kind = LiteralBool
	case "none":
		kind = LiteralNull
	default:
		return nil
	}
	return &Literal{Span: l.span(n), Kind: kind, Value: l.text(n)}
}

// joined lowers strings written side by side, which Python makes into one.
func (l *pyLowering) joined(n *gts.Node) Node {
	whole := &Literal{Span: l.span(n)}
	parts := l.nodes(n)
	for i, part := range parts {
		lit, ok := part.(*Literal)
		if !ok {
			return &Group{Span: whole.Span, Inner: parts}
		}
		if i == 0 {
			whole.Kind = lit.Kind
		}
		whole.Value += lit.Value
	}
	return whole
}

// str lowers one string. A string that can hold expressions becomes a Group of
// its text and those expressions.
func (l *pyLowering) str(n *gts.Node) Node {
	span := l.span(n)
	var opening, closing *gts.Node
	for i := range n.ChildCount() {
		switch c := n.Child(i); c.Type(l.lang) {
		case "string_start":
			opening = c
		case "string_end":
			closing = c
		}
	}
	if opening == nil || closing == nil {
		return &Literal{Span: span, Value: l.text(n)}
	}
	prefix := strings.ToLower(strings.TrimRight(l.text(opening), `"'`))
	if strings.ContainsAny(prefix, "ft") {
		g := &Group{Span: span}
		for _, c := range l.named(n) {
			switch c.Type(l.lang) {
			case "string_content":
				g.Inner = append(g.Inner, &Literal{Span: l.span(c), Value: l.text(c)})
			case "interpolation":
				g.Inner = append(g.Inner, l.interpolation(c)...)
			}
		}
		return g
	}
	lit := &Literal{Span: span, Value: string(l.src[opening.EndByte():closing.StartByte()])}
	switch {
	case strings.Contains(prefix, "b"):
		lit.Kind = LiteralBytes
	case !strings.Contains(prefix, "r"):
		lit.Value = pyUnescape(lit.Value)
	}
	return lit
}

// interpolation lowers the {value:{width}} of an f-string: the value, then the
// expressions in its format.
func (l *pyLowering) interpolation(n *gts.Node) []Node {
	out := l.fields(n, "expression")
	if format := l.field(n, "format_specifier"); format != nil {
		for _, c := range l.named(format) {
			if c.Type(l.lang) == "format_expression" || c.Type(l.lang) == "interpolation" {
				out = append(out, l.interpolation(c)...)
			}
		}
	}
	return out
}

// pyEscapes are the one-letter escapes.
var pyEscapes = map[byte]string{
	'\n': "", '\\': `\`, '\'': "'", '"': `"`, 'a': "\a", 'b': "\b",
	'f': "\f", 'n': "\n", 'r': "\r", 't': "\t", 'v': "\v",
}

// pyCodeEscapes are the escapes that give a character by its hex code, with
// the number of digits each takes.
var pyCodeEscapes = map[byte]int{'x': 2, 'u': 4, 'U': 8}

// pyUnescape resolves the escapes in a string. One it does not know stays as it
// is written, as Python does; \N{name} stays too.
func pyUnescape(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		next := s[i+1]
		if plain, ok := pyEscapes[next]; ok {
			b.WriteString(plain)
			i += 2
			continue
		}
		first, digits, base := i+2, pyCodeEscapes[next], 16
		if '0' <= next && next <= '7' {
			first, base = i+1, 8
			for digits = 1; digits < 3 && first+digits < len(s) && '0' <= s[first+digits] && s[first+digits] <= '7'; {
				digits++
			}
		}
		if digits > 0 && first+digits <= len(s) {
			if code, err := strconv.ParseUint(s[first:first+digits], base, 32); err == nil && code <= utf8.MaxRune {
				b.WriteRune(rune(code))
				i = first + digits
				continue
			}
		}
		b.WriteByte('\\')
		i++
	}
	return b.String()
}
