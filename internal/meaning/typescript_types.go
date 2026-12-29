package meaning

import (
	gts "github.com/odvcencio/gotreesitter"
)

// typeDef lowers an interface, a type alias or an enum.
func (l *tsLowering) typeDef(n *gts.Node) *TypeDef {
	def := &TypeDef{
		Span: l.span(n), Statement: l.span(n), Name: l.text(l.field(n, tsName)),
		TypeParams: l.typeParams(l.field(n, tsTypeParams)), Type: l.optional(l.field(n, tsValue)),
	}
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case "extends_type_clause":
			def.Bases = l.nodes(c)
		case "interface_body", "object_type":
			if def.Type == nil {
				def.Type = &Type{Span: l.span(c), Form: FormInterface, Inner: l.members(c)}
			}
		case "enum_body":
			def.Type = &Type{Span: l.span(c), Inner: l.enumMembers(c)}
		}
	}
	return def
}

func (l *tsLowering) enumMembers(body *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(body) {
		if c.Type(l.lang) == "enum_assignment" {
			out = append(out, l.node(c))
			continue
		}
		out = append(out, &Pair{Span: l.span(c), Key: l.key(c)})
	}
	return out
}

// written lowers a type as the source writes it, and returns nil for any other
// node.
func (l *tsLowering) written(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case "type_annotation", "opting_type_annotation", "adding_type_annotation", "omitting_type_annotation",
		"constraint", "default_type", grammarParensType, "asserts_annotation", "type_predicate_annotation",
		"template_type", "literal_type":
		// These only wrap a type.
		if inner := l.named(n); len(inner) == 1 {
			return l.node(inner[0])
		}
	case grammarTypeName:
		return &Type{Span: l.span(n), Form: FormNamed, Name: l.text(n)}
	case "predefined_type":
		return &Type{Span: l.span(n), Form: FormNamed, Name: l.text(n), BuiltIn: true}
	case "nested_type_identifier":
		t := &Type{Span: l.span(n), Form: FormNamed, Name: l.text(l.field(n, tsName))}
		if module := l.field(n, "module"); module != nil {
			t.Package = &Name{Span: l.span(module), Text: l.text(module)}
		}
		return t
	case "generic_type":
		return l.genericType(n)
	case "import_type":
		t := &Type{Span: l.span(n), Form: FormNamed, Name: l.text(l.field(n, "qualifier"))}
		if source := l.field(n, "argument"); source != nil {
			t.From = l.str(source).Value
		}
		t.Inner = l.nodes(l.field(n, tsTypeArguments))
		return t
	case "type_query":
		return &Type{Span: l.span(n), Form: FormOf, Inner: l.nodes(n)}
	case "object_type":
		return &Type{Span: l.span(n), Form: FormRecord, Inner: l.members(n)}
	case grammarArrayType:
		return &Type{Span: l.span(n), Form: FormList, Inner: l.nodes(n)}
	case "index_signature", "mapped_type_clause", "type_predicate":
		return l.unnamed(n)
	case "function_type", "constructor_type", "call_signature", "construct_signature":
		return l.functionType(n)
	case "tuple_type":
		return &Type{Span: l.span(n), Inner: l.tuple(n)}
	case "union_type", "intersection_type", "conditional_type", "infer_type", "lookup_type", "index_type_query",
		"readonly_type", "optional_type", "rest_type", "template_literal_type", "this_type", "existential_type":
		return &Type{Span: l.span(n), Inner: l.nodes(n)}
	}
	return nil
}

func (l *tsLowering) genericType(n *gts.Node) Node {
	args := l.nodes(l.field(n, tsTypeArguments))
	t, ok := l.optional(l.field(n, tsName)).(*Type)
	if !ok {
		return &Type{Span: l.span(n), Inner: args}
	}
	t.Span, t.Inner = l.span(n), args
	return t
}

// unnamed lowers a type that also names a variable, which is no use of it.
func (l *tsLowering) unnamed(n *gts.Node) Node {
	t := &Type{Span: l.span(n)}
	if n.Type(l.lang) == "index_signature" {
		t.Form = FormMap
	}
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && !l.extra(c) && n.FieldNameForChild(i, l.lang) != tsName {
			t.Inner = append(t.Inner, l.node(c))
		}
	}
	return t
}

func (l *tsLowering) functionType(n *gts.Node) Node {
	s := l.signature(n)
	t := &Type{Span: l.span(n), Inner: appendParams(s.appendTo(nil), l.typeParams(l.field(n, tsTypeParams)))}
	// A construct signature keeps its result under another name.
	t.Inner = appendNode(t.Inner, l.optional(l.field(n, tsType)))
	return t
}

// tuple lowers the types a tuple holds, without the labels it can give them.
func (l *tsLowering) tuple(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case "required_parameter", "optional_parameter":
			out = appendNode(out, l.optional(l.field(c, tsType)))
		default:
			out = append(out, l.node(c))
		}
	}
	return out
}

// typeParams lowers the <T extends Bound = Default> of a generic definition.
func (l *tsLowering) typeParams(list *gts.Node) []*Param {
	if list == nil {
		return nil
	}
	var out []*Param
	for _, n := range l.named(list) {
		out = append(out, &Param{
			Span: l.span(n), Names: []string{l.text(l.field(n, tsName))},
			Type: l.optional(l.field(n, "constraint")), Default: l.optional(l.field(n, tsValue)),
		})
	}
	return out
}
