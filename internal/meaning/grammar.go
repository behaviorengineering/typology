package meaning

import gts "github.com/odvcencio/gotreesitter"

// grammarComment is what every grammar here calls a comment.
const grammarComment = "comment"

// grammarParens is what they call an expression in round brackets.
const grammarParens = "parenthesized_expression"

// Nodes that at least two grammars call the same.
const (
	grammarArrayType  = "array_type"
	grammarIf         = "if_statement"
	grammarParensType = "parenthesized_type"
	grammarReturn     = "return_statement"
	grammarTypeName   = "type_identifier"
	grammarUnary      = "unary_expression"
)

// grammarSource reads the nodes a grammar made of one file.
type grammarSource struct {
	lang *gts.Language
	src  []byte
}

// extra reports a node that can sit anywhere and carries no meaning: a comment,
// or a backslash that carries a Python line on.
func (g *grammarSource) extra(n *gts.Node) bool {
	t := n.Type(g.lang)
	return t == grammarComment || t == "line_continuation"
}

// named returns the children that carry meaning: no punctuation, no comments.
func (g *grammarSource) named(n *gts.Node) []*gts.Node {
	var out []*gts.Node
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && !g.extra(c) {
			out = append(out, c)
		}
	}
	return out
}

func (g *grammarSource) hasToken(n *gts.Node, token string) bool {
	for i := range n.ChildCount() {
		if c := n.Child(i); !c.IsNamed() && c.Type(g.lang) == token {
			return true
		}
	}
	return false
}

func (g *grammarSource) field(n *gts.Node, name string) *gts.Node {
	return n.ChildByFieldName(name, g.lang)
}

func (g *grammarSource) text(n *gts.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(g.src)
}

func (g *grammarSource) span(n *gts.Node) Span {
	return Span{
		Start: int(n.StartByte()), End: int(n.EndByte()),
		FirstLine: int(n.StartPoint().Row) + 1, LastLine: int(n.EndPoint().Row) + 1,
	}
}
