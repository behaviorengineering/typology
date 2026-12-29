package meaning

import (
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/python"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// PythonReader lowers Python files. It reuses one parser, so it must not be
// shared between goroutines.
type PythonReader struct {
	lang   *gts.Language
	parser *gts.Parser
}

// NewPythonReader returns a reader for Python source.
func NewPythonReader() *PythonReader {
	lang := python.Language()
	return &PythonReader{lang: lang, parser: gts.NewParser(lang)}
}

// Read lowers one Python file. Source that the grammar cannot read in full
// gives an error, beside what it made of the file, if anything, marked Incomplete.
func (r *PythonReader) Read(src []byte) (*File, error) {
	tree, err := r.parser.ParseStrict(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInvalid, "meaning.PythonReader.Read", "parse python source")
	}
	root := tree.RootNode()
	if root == nil {
		return nil, terrors.New(terrors.CodeInvalid, "meaning.PythonReader.Read", "python source gave no tree")
	}
	l := pyLowering{grammarSource: grammarSource{lang: r.lang, src: src}, file: &File{Incomplete: root.HasErrorOrMissing()}}
	l.file.Decls = l.nodes(root)
	if l.file.Incomplete {
		return l.file, terrors.New(terrors.CodeInvalid, "meaning.PythonReader.Read", "python source has a syntax error")
	}
	return l.file, nil
}

// Grammar nodes and fields that several lowerings ask for.
const (
	pyIdentifier     = "identifier"
	pyAttribute      = "attribute"
	pyBlock          = "block"
	pyAssignment     = "assignment"
	pyAliasedImport  = "aliased_import"
	pyRelativeImport = "relative_import"
	pyElif           = "elif_clause"
	pyElse           = "else_clause"
	pyListSplat      = "list_splat_pattern"
	pyDictSplat      = "dictionary_splat_pattern"
	pyTypeParameter  = "type_parameter"

	pyName        = "name"
	pyBody        = "body"
	pyLeft        = "left"
	pyRight       = "right"
	pyType        = "type" // also the node around every written type.
	pyValue       = "value"
	pyCondition   = "condition"
	pyConsequence = "consequence"
)

// pyLowering turns the Python grammar's nodes into shapes. Every name of a
// Python grammar node stays in this file and python_strings.go.
type pyLowering struct {
	grammarSource
	file *File
}

// nodes lowers everything inside n.
func (l *pyLowering) nodes(n *gts.Node) []Node {
	if n == nil {
		return nil
	}
	var out []Node
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case "import_statement":
			out = append(out, l.imports(c)...)
		default:
			out = append(out, l.node(c))
		}
	}
	return out
}

func (l *pyLowering) optional(n *gts.Node) Node {
	if n == nil {
		return nil
	}
	return l.node(n)
}

// node lowers any statement or expression.
func (l *pyLowering) node(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case pyIdentifier:
		return &Name{Span: l.span(n), Text: l.text(n)}
	case pyAttribute:
		return &Member{Span: l.span(n), Of: l.optional(l.field(n, "object")), Name: l.text(l.field(n, pyAttribute))}
	case "dotted_name", "member_type":
		return l.dotted(n)
	case grammarParens, pyType, "case_pattern":
		// These only wrap an expression.
		if inner := l.named(n); len(inner) == 1 {
			return l.node(inner[0])
		}
	case "call":
		return l.call(n)
	case "keyword_argument":
		return &Pair{Span: l.span(n), Key: l.optional(l.field(n, pyName)), Value: l.optional(l.field(n, pyValue))}
	case "pair":
		return &Pair{Span: l.span(n), Key: l.optional(l.field(n, "key")), Value: l.optional(l.field(n, pyValue))}
	case "list_splat", "dictionary_splat", "splat_type", pyListSplat, pyDictSplat:
		s := &Spread{Span: l.span(n)}
		if inner := l.nodes(n); len(inner) == 1 {
			s.Of = inner[0]
		}
		return s
	case "tuple_pattern":
		// (x) = 1 puts the value in x, and (x,) = y takes y apart.
		if inner := l.named(n); len(inner) == 1 && !l.hasToken(n, ",") {
			return l.node(inner[0])
		}
		return &Collection{Span: l.span(n), Items: l.nodes(n)}
	case "list", "tuple", "set", "dictionary", "expression_list", "pattern_list", "list_pattern":
		return &Collection{Span: l.span(n), Items: l.nodes(n)}
	case "lambda":
		body := l.field(n, pyBody)
		fn := &Lambda{Span: l.span(n), Signature: Signature{Params: l.params(l.field(n, "parameters"))}}
		if body != nil {
			fn.Body = &Group{Span: l.span(body), Inner: []Node{l.node(body)}}
		}
		return fn
	case "subscript":
		return &Index{Span: l.span(n), Of: l.optional(l.field(n, pyValue)), At: l.fields(n, "subscript")}
	case "generic_type":
		return l.genericType(n)
	}
	if v := l.literal(n); v != nil {
		return v
	}
	if o := l.operation(n); o != nil {
		return o
	}
	if s := l.statement(n); s != nil {
		return s
	}
	return &Group{Span: l.span(n), Inner: l.nodes(n)}
}

// statement lowers the shapes that say what code does, and returns nil for any
// other node.
func (l *pyLowering) statement(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case "import_from_statement", "future_import_statement":
		return l.importFrom(n)
	case "decorated_definition":
		return l.decorated(n)
	case "function_definition":
		return l.function(n)
	case "class_definition":
		return l.class(n)
	case "type_alias_statement":
		return l.typeAlias(n)
	case pyAssignment:
		return l.assign(n)
	case "named_expression":
		// The assignment is inside a value, so it is no statement of its own.
		return &Group{Span: l.span(n), Inner: []Node{&Assign{
			Span: l.span(n), Targets: l.fields(n, pyName), Values: l.fields(n, pyValue),
		}}}
	case "as_pattern":
		return l.asPattern(n)
	case "for_in_clause":
		return l.each(n)
	case "return_statement":
		return &Return{Span: l.span(n), Values: l.nodes(n)}
	case "global_statement", "nonlocal_statement":
		o := &Outer{Span: l.span(n), Module: n.Type(l.lang) == "global_statement"}
		for _, name := range l.named(n) {
			o.Names = append(o.Names, l.text(name))
		}
		return o
	case "if_statement":
		return l.condition(n)
	case "match_statement":
		return l.match(n)
	case "for_statement":
		return &Group{Span: l.span(n), Inner: append([]Node{l.each(n)}, l.blocks(n)...)}
	case "while_statement":
		return &Group{Span: l.span(n), Inner: append(l.fields(n, pyCondition), l.blocks(n)...)}
	case "try_statement":
		return l.try(n)
	case pyBlock:
		return l.block(n)
	}
	return nil
}

func (l *pyLowering) block(n *gts.Node) *Group {
	return &Group{Span: l.span(n), Inner: l.nodes(n), Block: true}
}

// blocks lowers the body of a loop and the else branch that runs after it.
func (l *pyLowering) blocks(n *gts.Node) []Node {
	out := l.fields(n, pyBody)
	for _, c := range l.named(n) {
		if c.Type(l.lang) == pyElse {
			out = append(out, l.fields(c, pyBody)...)
		}
	}
	return out
}

// condition lowers an if statement, with a case for each branch.
func (l *pyLowering) condition(n *gts.Node) *Switch {
	s := &Switch{Span: l.span(n)}
	s.Cases = append(s.Cases, l.branch(n, l.field(n, pyConsequence)))
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case pyElif:
			s.Cases = append(s.Cases, l.branch(c, l.field(c, pyConsequence)))
		case pyElse:
			s.Cases = append(s.Cases, l.branch(c, l.field(c, pyBody)))
		}
	}
	first := s.Cases[0]
	if body := l.field(n, pyConsequence); body != nil {
		end := l.span(body)
		first.End, first.LastLine = end.End, end.LastLine
	}
	return s
}

func (l *pyLowering) branch(n, body *gts.Node) *Case {
	return &Case{Span: l.span(n), Values: l.fields(n, pyCondition), Body: l.nodes(body)}
}

func (l *pyLowering) match(n *gts.Node) *Switch {
	s := &Switch{Span: l.span(n)}
	if on := l.fields(n, "subject"); len(on) == 1 {
		s.On = on[0]
	} else {
		s.On = &Collection{Span: l.span(n), Items: on}
	}
	body := l.field(n, pyBody)
	if body == nil {
		return s
	}
	for _, c := range l.named(body) {
		if c.Type(l.lang) != "case_clause" {
			continue
		}
		one := &Case{Span: l.span(c), Body: l.nodes(l.field(c, pyConsequence))}
		for _, part := range l.named(c) {
			if part.Type(l.lang) != pyBlock {
				one.Values = append(one.Values, l.node(part))
			}
		}
		s.Cases = append(s.Cases, one)
	}
	return s
}

// try lowers a try statement to its blocks, with a case for each error it
// catches.
func (l *pyLowering) try(n *gts.Node) *Group {
	g := &Group{Span: l.span(n)}
	for _, part := range l.named(n) {
		switch part.Type(l.lang) {
		case pyElse, "finally_clause":
			g.Inner = append(g.Inner, l.nodes(part)...)
		case "except_clause", "except_group_clause":
			c := &Case{Span: l.span(part), Values: l.fields(part, pyValue)}
			for _, body := range l.named(part) {
				if body.Type(l.lang) == pyBlock {
					c.Body = l.nodes(body)
				}
			}
			g.Inner = append(g.Inner, c)
		default:
			g.Inner = append(g.Inner, l.node(part))
		}
	}
	return g
}

// each lowers the "for x in y" of a loop or a comprehension.
func (l *pyLowering) each(n *gts.Node) *Assign {
	a := &Assign{Span: l.span(n), Targets: l.fields(n, pyLeft), Values: l.fields(n, pyRight), Each: true}
	if len(a.Values) > 1 {
		a.Values = []Node{&Collection{Span: a.Span, Items: a.Values}}
	}
	if right := l.field(n, pyRight); right != nil {
		end := l.span(right)
		a.End, a.LastLine = end.End, end.LastLine
	}
	return a
}

// assign lowers a = b = value to one Assign with every target.
func (l *pyLowering) assign(n *gts.Node) *Assign {
	a := &Assign{Span: l.span(n)}
	for {
		a.Targets = append(a.Targets, l.fields(n, pyLeft)...)
		if t := l.field(n, pyType); t != nil {
			a.Type = l.node(t)
		}
		right := l.field(n, pyRight)
		if right == nil {
			return a
		}
		if right.Type(l.lang) != pyAssignment {
			a.Values = []Node{l.node(right)}
			return a
		}
		n = right
	}
}

// asPattern lowers "value as name" in a with, an except or a case.
func (l *pyLowering) asPattern(n *gts.Node) Node {
	parts := l.nodes(n)
	if len(parts) != 2 {
		return &Group{Span: l.span(n), Inner: parts}
	}
	target := parts[1]
	if g, ok := target.(*Group); ok && len(g.Inner) == 1 {
		target = g.Inner[0]
	}
	return &Assign{Span: l.span(n), Targets: []Node{target}, Values: parts[:1]}
}

// imports lowers one import statement, which can name several packages.
func (l *pyLowering) imports(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		member := l.importMember(c)
		imp := &Import{Span: l.span(n), Path: member.Name, Name: member.Local}
		if imp.Alias = c.Type(l.lang) == pyAliasedImport; !imp.Alias {
			// import shop.cart makes shop available, and cart through it.
			imp.Name, _, _ = strings.Cut(imp.Path, ".")
		}
		l.file.Imports = append(l.file.Imports, imp)
		out = append(out, imp)
	}
	return out
}

func (l *pyLowering) importMember(n *gts.Node) ImportMember {
	if n.Type(l.lang) == pyAliasedImport {
		return ImportMember{Name: l.dottedText(l.field(n, pyName)), Local: l.text(l.field(n, "alias"))}
	}
	name := l.dottedText(n)
	return ImportMember{Name: name, Local: name}
}

func (l *pyLowering) importFrom(n *gts.Node) *Import {
	imp := &Import{Span: l.span(n)}
	module := l.field(n, "module_name")
	switch {
	case module == nil:
		imp.Path = "__future__"
	case module.Type(l.lang) == pyRelativeImport:
		for _, part := range l.named(module) {
			if part.Type(l.lang) == "import_prefix" {
				imp.Level = strings.Count(l.text(part), ".")
			} else {
				imp.Path = l.dottedText(part)
			}
		}
	default:
		imp.Path = l.dottedText(module)
	}
	for i := range n.ChildCount() {
		c := n.Child(i)
		switch {
		case c.Type(l.lang) == "wildcard_import":
			imp.Members = append(imp.Members, ImportMember{Name: "*", Local: "*"})
		case c.IsNamed() && n.FieldNameForChild(i, l.lang) == pyName:
			imp.Members = append(imp.Members, l.importMember(c))
		}
	}
	l.file.Imports = append(l.file.Imports, imp)
	return imp
}

// dottedText joins a dotted name, which can hold spaces between its parts.
func (l *pyLowering) dottedText(n *gts.Node) string {
	if n == nil {
		return ""
	}
	var parts []string
	for _, c := range l.named(n) {
		parts = append(parts, l.text(c))
	}
	return strings.Join(parts, ".")
}

// dotted lowers a.b.c, written where the grammar does not call it an attribute.
func (l *pyLowering) dotted(n *gts.Node) Node {
	var out Node
	for _, c := range l.named(n) {
		if out == nil {
			out = l.node(c)
			continue
		}
		span := l.span(c)
		start := out.Source()
		span.Start, span.FirstLine = start.Start, start.FirstLine
		out = &Member{Span: span, Of: out, Name: l.text(c)}
	}
	if out == nil {
		return &Group{Span: l.span(n)}
	}
	return out
}

func (l *pyLowering) decorated(n *gts.Node) Node {
	var decorators []Node
	for _, c := range l.named(n) {
		if c.Type(l.lang) == "decorator" {
			decorators = append(decorators, l.nodes(c)...)
		}
	}
	def := l.optional(l.field(n, "definition"))
	switch d := def.(type) {
	case *Func:
		d.Decorators = decorators
	case *TypeDef:
		d.Decorators = decorators
	case nil:
		return &Group{Span: l.span(n), Inner: decorators}
	}
	return def
}

func (l *pyLowering) function(n *gts.Node) *Func {
	fn := &Func{
		Span: l.span(n), Name: l.text(l.field(n, pyName)),
		Signature:  Signature{Params: l.params(l.field(n, "parameters"))},
		TypeParams: l.typeParams(l.field(n, "type_parameters")), Body: l.body(n),
	}
	if result := l.field(n, "return_type"); result != nil {
		fn.Results = []*Param{{Span: l.span(result), Type: l.node(result)}}
	}
	return fn
}

func (l *pyLowering) class(n *gts.Node) *TypeDef {
	def := &TypeDef{
		Span: l.span(n), Name: l.text(l.field(n, pyName)),
		TypeParams: l.typeParams(l.field(n, "type_parameters")),
		Bases:      l.nodes(l.field(n, "superclasses")), Body: l.body(n),
	}
	def.Statement = def.Span
	return def
}

func (l *pyLowering) body(n *gts.Node) *Group {
	if body := l.field(n, pyBody); body != nil {
		return l.block(body)
	}
	return &Group{Span: l.span(n), Block: true}
}

func (l *pyLowering) typeAlias(n *gts.Node) Node {
	def := &TypeDef{Span: l.span(n), Statement: l.span(n), Type: l.optional(l.field(n, pyRight))}
	left := l.field(n, pyLeft)
	for left != nil && left.Type(l.lang) == pyType && len(l.named(left)) == 1 {
		left = l.named(left)[0]
	}
	if left == nil {
		return &Group{Span: def.Span}
	}
	if left.Type(l.lang) == pyIdentifier {
		def.Name = l.text(left)
		return def
	}
	for _, c := range l.named(left) {
		switch c.Type(l.lang) {
		case pyIdentifier:
			def.Name = l.text(c)
		case pyTypeParameter:
			def.TypeParams = l.typeParams(c)
		}
	}
	return def
}

// typeParams lowers the [T: Bound, *Ts] of a generic definition.
func (l *pyLowering) typeParams(list *gts.Node) []*Param {
	if list == nil {
		return nil
	}
	var out []*Param
	for _, n := range l.named(list) {
		p := &Param{Span: l.span(n)}
		inner := n
		for inner.Type(l.lang) == pyType && len(l.named(inner)) == 1 {
			inner = l.named(inner)[0]
		}
		switch parts := l.named(inner); {
		case inner.Type(l.lang) == "constrained_type" && len(parts) == 2:
			p.Names, p.Type = []string{l.text(parts[0])}, l.node(parts[1])
		case inner.Type(l.lang) == "splat_type" && len(parts) == 1:
			p.Names, p.Rest = []string{l.text(parts[0])}, true
		default:
			p.Names = []string{l.text(inner)}
		}
		out = append(out, p)
	}
	return out
}

func (l *pyLowering) params(list *gts.Node) []*Param {
	if list == nil {
		return nil
	}
	var out []*Param
	for _, n := range l.named(list) {
		switch n.Type(l.lang) {
		case "positional_separator", "keyword_separator":
			continue
		}
		p := &Param{Span: l.span(n), Type: l.optional(l.field(n, pyType)), Default: l.optional(l.field(n, pyValue))}
		name := n
		switch n.Type(l.lang) {
		case "default_parameter", "typed_default_parameter":
			name = l.field(n, pyName)
		case "typed_parameter":
			if parts := l.named(n); len(parts) > 0 {
				name = parts[0]
			}
		}
		if name == nil {
			continue
		}
		switch name.Type(l.lang) {
		case pyListSplat, pyDictSplat:
			p.Rest = true
			if parts := l.named(name); len(parts) == 1 {
				name = parts[0]
			}
		}
		p.Names = []string{l.text(name)}
		out = append(out, p)
	}
	return out
}

func (l *pyLowering) call(n *gts.Node) *Call {
	c := &Call{Span: l.span(n), Callee: l.optional(l.field(n, "function"))}
	switch args := l.field(n, "arguments"); {
	case args == nil:
	case args.Type(l.lang) == "argument_list":
		c.Args = l.nodes(args)
	default:
		// f(x for x in y) has no list around its one argument.
		c.Args = []Node{l.node(args)}
	}
	return c
}

// genericType lowers the list[int] of a written type.
func (l *pyLowering) genericType(n *gts.Node) Node {
	i := &Index{Span: l.span(n)}
	for _, c := range l.named(n) {
		if c.Type(l.lang) == pyTypeParameter {
			i.At = append(i.At, l.nodes(c)...)
		} else {
			i.Of = l.node(c)
		}
	}
	return i
}

func (l *pyLowering) operation(n *gts.Node) Node {
	o := &Operation{Span: l.span(n)}
	switch n.Type(l.lang) {
	case "binary_operator", "boolean_operator", "unary_operator":
		o.Op = l.text(l.field(n, "operator"))
	case "augmented_assignment":
		o.Op, o.Stores = l.text(l.field(n, "operator")), true
	case "not_operator":
		o.Op = "not"
	case "union_type":
		o.Op = "|"
	case "comparison_operator":
		var ops []string
		for i := range n.ChildCount() {
			if c := n.Child(i); !c.IsNamed() {
				ops = append(ops, strings.Join(strings.Fields(l.text(c)), " "))
			}
		}
		o.Op = strings.Join(ops, " ")
	default:
		return nil
	}
	o.Operands = l.nodes(n)
	return o
}

// fields lowers every child that n holds under one field name.
func (l *pyLowering) fields(n *gts.Node, name string) []Node {
	var out []Node
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && !l.extra(c) && n.FieldNameForChild(i, l.lang) == name {
			out = append(out, l.node(c))
		}
	}
	return out
}
