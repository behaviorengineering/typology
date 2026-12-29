package meaning

import (
	"strings"

	gts "github.com/odvcencio/gotreesitter"
)

// statement lowers the shapes that say what code does, and returns nil for any
// other node.
func (l *tsLowering) statement(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case "import_statement":
		return l.imports(n)
	case "export_statement":
		return l.export(n)
	case "import_alias":
		return l.importAlias(n)
	case "function_declaration", "generator_function_declaration", "function_signature":
		return l.function(n)
	case "class_declaration", "abstract_class_declaration":
		return l.class(n)
	case "interface_declaration", "type_alias_declaration", "enum_declaration":
		return l.typeDef(n)
	case "variable_declarator":
		return &Assign{
			Span: l.span(n), Declares: true, Targets: l.optionals(l.field(n, tsName)),
			Type: l.optional(l.field(n, tsType)), Values: l.optionals(l.field(n, tsValue)),
		}
	case "assignment_expression", "assignment_pattern", "object_assignment_pattern":
		return l.assignPart(n)
	case grammarReturn:
		return &Return{Span: l.span(n), Values: l.nodes(n)}
	case grammarIf:
		return l.condition(n)
	case "switch_statement":
		return l.choice(n)
	case "for_in_statement":
		return &Group{Span: l.span(n), Inner: append([]Node{l.each(n)}, l.run(l.field(n, tsBody))...)}
	case "catch_clause":
		c := &Case{Span: l.span(n), Body: l.run(l.field(n, tsBody))}
		if name := l.field(n, "parameter"); name != nil {
			c.Values = []Node{&Assign{
				Span: l.span(name), Declares: true, Targets: []Node{l.node(name)}, Type: l.optional(l.field(n, tsType)),
			}}
		}
		return c
	case tsStatementBlock:
		return l.block(n)
	}
	return nil
}

func (l *tsLowering) assignPart(n *gts.Node) *Assign {
	return &Assign{Span: l.span(n), Targets: l.optionals(l.field(n, tsLeft)), Values: l.optionals(l.field(n, tsRight))}
}

// run lowers the statements of a branch or a loop, with or without brackets.
func (l *tsLowering) run(n *gts.Node) []Node {
	switch {
	case n == nil:
		return nil
	case n.Type(l.lang) == tsStatementBlock:
		return l.nodes(n)
	}
	return l.statements(n)
}

// condition lowers an if statement, with a case for each branch.
func (l *tsLowering) condition(n *gts.Node) *Switch {
	s := &Switch{Span: l.span(n)}
	for {
		s.Cases = append(s.Cases, &Case{
			Span: l.span(n), Values: l.optionals(l.field(n, tsCondition)), Body: l.run(l.field(n, "consequence")),
		})
		other := l.field(n, "alternative")
		if other == nil {
			return s
		}
		rest := l.named(other)
		if len(rest) == 1 && rest[0].Type(l.lang) == grammarIf {
			n = rest[0]
			continue
		}
		last := &Case{Span: l.span(other)}
		for _, c := range rest {
			last.Body = append(last.Body, l.run(c)...)
		}
		s.Cases = append(s.Cases, last)
		return s
	}
}

func (l *tsLowering) choice(n *gts.Node) *Switch {
	s := &Switch{Span: l.span(n), On: l.optional(l.field(n, tsValue))}
	body := l.field(n, tsBody)
	if body == nil {
		return s
	}
	for _, c := range l.named(body) {
		one := &Case{Span: l.span(c), Values: l.optionals(l.field(c, tsValue))}
		for i := range c.ChildCount() {
			if part := c.Child(i); part.IsNamed() && !l.extra(part) && c.FieldNameForChild(i, l.lang) != tsValue {
				one.Body = append(one.Body, l.statements(part)...)
			}
		}
		s.Cases = append(s.Cases, one)
	}
	return s
}

// each lowers the "const x of y" of a loop.
func (l *tsLowering) each(n *gts.Node) *Assign {
	return &Assign{
		Span: l.span(n), Each: true, Declares: l.field(n, "kind") != nil,
		Targets: l.optionals(l.field(n, tsLeft)), Values: l.optionals(l.field(n, tsRight)),
	}
}

// importAlias lowers import a = B.C, which names part of a namespace.
func (l *tsLowering) importAlias(n *gts.Node) Node {
	parts := l.nodes(n)
	if len(parts) != 2 {
		return &Group{Span: l.span(n), Inner: parts}
	}
	return &Assign{Span: l.span(n), Declares: true, Targets: parts[:1], Values: parts[1:]}
}

func (l *tsLowering) imports(n *gts.Node) Node {
	imp := &Import{Span: l.span(n), TypesOnly: l.hasToken(n, tsType)}
	source := l.field(n, "source")
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case "import_clause":
			for _, part := range l.named(c) {
				l.importPart(imp, part)
			}
		case "import_require_clause":
			// import a = require('b') names the whole package.
			source = l.field(c, "source")
			l.importPart(imp, c)
		}
	}
	return l.imported(imp, source)
}

// imported fills in the path and lists the import in the file.
func (l *tsLowering) imported(imp *Import, source *gts.Node) *Import {
	if source != nil {
		imp.Path = strings.TrimSpace(l.str(source).Value)
	}
	l.file.Imports = append(l.file.Imports, imp)
	return imp
}

func (l *tsLowering) importPart(imp *Import, n *gts.Node) {
	switch n.Type(l.lang) {
	case tsIdentifier:
		imp.Members = append(imp.Members, ImportMember{Name: "default", Local: l.text(n)})
	case "namespace_import", "namespace_export", "import_require_clause":
		if parts := l.named(n); len(parts) > 0 {
			imp.Name, imp.Alias = l.text(parts[0]), true
		}
	case "named_imports", "export_clause":
		imp.Members = append(imp.Members, l.importMembers(n)...)
	}
}

func (l *tsLowering) importMembers(clause *gts.Node) []ImportMember {
	var out []ImportMember
	for _, n := range l.named(clause) {
		name, _ := l.memberName(l.field(n, tsName))
		if name == "" {
			continue
		}
		m := ImportMember{Name: name, Local: name, TypeOnly: l.hasToken(n, tsType)}
		if alias := l.field(n, tsAlias); alias != nil {
			m.Local, _ = l.memberName(alias)
		}
		out = append(out, m)
	}
	return out
}

func (l *tsLowering) export(n *gts.Node) Node {
	out := &Export{Span: l.span(n), Default: l.hasToken(n, "default")}
	var decorators []Node
	if source := l.field(n, "source"); source != nil {
		imp := &Import{Span: out.Span, TypesOnly: l.hasToken(n, tsType)}
		for _, c := range l.named(n) {
			l.importPart(imp, c)
		}
		if l.hasToken(n, "*") {
			imp.Members = append(imp.Members, ImportMember{Name: "*", Local: "*"})
		}
		out.From = l.imported(imp, source)
		return out
	}
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case tsDecorator:
			decorators = append(decorators, l.nodes(c)...)
		case "export_clause":
			out.Members = l.importMembers(c)
		default:
			out.Decls = append(out.Decls, l.statements(c)...)
		}
	}
	if len(decorators) == 0 {
		return out
	}
	if len(out.Decls) == 1 {
		if def, ok := out.Decls[0].(*TypeDef); ok {
			def.Decorators = append(decorators, def.Decorators...)
			return out
		}
	}
	out.Decls = append(decorators, out.Decls...)
	return out
}
