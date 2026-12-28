package meaning

import gts "github.com/odvcencio/gotreesitter"

// Only the declaration of x tells the element x[i] from the instance x[T], so
// the grammar reads one or the other as the code around it suggests. The
// functions here settle on one shape: a call of x[y] has type arguments when y
// can be a type, and anywhere else x[y] is a Group of values.

// value lowers a node that stands for a value, even where the grammar took it
// for a type.
func (l *goLowering) value(n *gts.Node) Node {
	if n == nil {
		return &Group{}
	}
	switch n.Type(l.lang) {
	case "type_identifier":
		return &Name{Span: l.span(n), Text: l.text(n)}
	case "qualified_type":
		return l.member(n, l.field(n, "package"), l.field(n, "name"))
	case goPointer:
		if inner := l.named(n); len(inner) == 1 {
			return &Pointer{Span: l.span(n), Of: l.value(inner[0])}
		}
	case goGeneric:
		parts := []*gts.Node{l.field(n, "type")}
		return l.instance(n, append(parts, l.named(l.field(n, "type_arguments"))...))
	case "parenthesized_type", "type_elem":
		if inner := l.named(n); len(inner) == 1 {
			return l.value(inner[0])
		}
	}
	return l.node(n)
}

// instance lowers x[y], or x[A, B], whose parts are x and what is in brackets.
func (l *goLowering) instance(n *gts.Node, parts []*gts.Node) Node {
	switch parts[0].Type(l.lang) {
	case "map_type", "slice_type", "array_type", goChannel:
		if t, ok := l.node(parts[0]).(*Type); ok {
			l.giveTypeArgs(t, l.span(n), parts[1:])
			return t
		}
	}
	g := &Group{Span: l.span(n)}
	for i, part := range parts {
		if i > 0 && len(parts) > 2 {
			g.Inner = append(g.Inner, l.node(part))
			continue
		}
		g.Inner = append(g.Inner, l.value(part))
	}
	return g
}

// giveTypeArgs moves args to the last type named in t: the grammar can read
// map[K]*V[T] as an instance of map[K]*V.
func (l *goLowering) giveTypeArgs(t *Type, whole Span, args []*gts.Node) {
	for {
		t.End, t.LastLine = whole.End, whole.LastLine
		if len(t.Inner) == 0 {
			break
		}
		last, ok := t.Inner[len(t.Inner)-1].(*Type)
		if !ok {
			return
		}
		t = last
	}
	for _, arg := range args {
		t.Inner = append(t.Inner, l.node(arg))
	}
}

// typeArgs splits the called x[T] into x and its type arguments, if it has any.
func (l *goLowering) typeArgs(callee *gts.Node) (*gts.Node, []Node) {
	switch callee.Type(l.lang) {
	case goGeneric:
		return l.field(callee, "type"), l.nodes(l.field(callee, "type_arguments"))
	case "type_instantiation_expression":
		if parts := l.named(callee); len(parts) > 1 {
			var args []Node
			for _, part := range parts[1:] {
				args = append(args, l.node(part))
			}
			return parts[0], args
		}
	case goIndex:
		if arg := l.asType(l.field(callee, "index")); arg != nil {
			return l.field(callee, "operand"), []Node{arg}
		}
	}
	return callee, nil
}

// asType lowers an expression as the type it can stand for, or returns nil.
func (l *goLowering) asType(n *gts.Node) Node {
	if n == nil {
		return nil
	}
	t := &Type{Span: l.span(n), Form: FormNamed}
	switch n.Type(l.lang) {
	case goIdentifier:
		t.Name = l.text(n)
	case "selector_expression":
		pkg := l.field(n, "operand")
		if pkg == nil || pkg.Type(l.lang) != goIdentifier {
			return nil
		}
		t.Name = l.text(l.field(n, "field"))
		t.Package = &Name{Span: t.Span, Text: l.text(pkg), From: l.imports[l.text(pkg)]}
		t.From = t.Package.From
	case "unary_expression":
		target := l.asType(l.field(n, "operand"))
		if target == nil || !l.hasToken(n, "*") {
			return nil
		}
		t.Form, t.Inner = FormPointer, []Node{target}
	case "parenthesized_expression":
		if inner := l.named(n); len(inner) == 1 {
			return l.asType(inner[0])
		}
		return nil
	case goIndex:
		base, ok := l.asType(l.field(n, "operand")).(*Type)
		arg := l.asType(l.field(n, "index"))
		if !ok || arg == nil {
			return nil
		}
		t.Name, t.From, t.Package, t.Inner = base.Name, base.From, base.Package, []Node{arg}
	default:
		if typ := l.typ(n); typ != nil {
			return typ
		}
		return nil
	}
	return t
}
