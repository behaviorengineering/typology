package meaning

import (
	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// TypeScriptReader lowers TypeScript files. It reuses its parsers, so it must
// not be shared between goroutines.
type TypeScriptReader struct {
	plain, jsx tsGrammar
}

type tsGrammar struct {
	lang   *gts.Language
	parser *gts.Parser
}

func newTSGrammar(lang *gts.Language) tsGrammar {
	return tsGrammar{lang: lang, parser: gts.NewParser(lang)}
}

// NewTypeScriptReader returns a reader for TypeScript source.
func NewTypeScriptReader() *TypeScriptReader {
	return &TypeScriptReader{plain: newTSGrammar(typescript.Language()), jsx: newTSGrammar(tsx.Language())}
}

// Read lowers one TypeScript file; jsx says that it can hold JSX, as a .tsx
// file can. Source that the grammar cannot read in full gives no error: the
// file is marked Incomplete and holds what the grammar made of it.
func (r *TypeScriptReader) Read(src []byte, jsx bool) (*File, error) {
	g := r.plain
	if jsx {
		g = r.jsx
	}
	tree, err := g.parser.Parse(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInvalid, "meaning.TypeScriptReader.Read", "parse typescript source")
	}
	root := tree.RootNode()
	if root == nil {
		return nil, terrors.New(terrors.CodeInvalid, "meaning.TypeScriptReader.Read", "typescript source gave no tree")
	}
	l := tsLowering{grammarSource: grammarSource{lang: g.lang, src: src}, file: &File{Incomplete: root.HasErrorOrMissing()}}
	l.file.Decls = l.nodes(root)
	return l.file, nil
}

// Grammar nodes and fields that several lowerings ask for.
const (
	tsIdentifier     = "identifier"
	tsThis           = "this"
	tsStatementBlock = "statement_block"
	tsDecorator      = "decorator"
	tsTypeArguments  = "type_arguments"
	tsMethod         = "method_definition"
	tsAbstractMethod = "abstract_method_signature"
	tsMethodSig      = "method_signature"
	tsClassField     = "public_field_definition"
	tsPropertySig    = "property_signature"
	tsShorthandPart  = "shorthand_property_identifier_pattern"
	tsRestPattern    = "rest_pattern"
	tsStringNode     = "string"

	tsName       = "name"
	tsType       = "type" // also the keyword of a type-only import.
	tsValue      = "value"
	tsBody       = "body"
	tsLeft       = "left"
	tsRight      = "right"
	tsObject     = "object" // also the node of an object value.
	tsProperty   = "property"
	tsParams     = "parameters"
	tsArguments  = "arguments"
	tsTypeParams = "type_parameters"
	tsAlias      = "alias"
	tsOperator   = "operator"
	tsCondition  = "condition"
)

// tsLowering turns the TypeScript grammar's nodes into shapes. Every name of a
// TypeScript grammar node stays in the typescript files of this package.
type tsLowering struct {
	grammarSource
	file *File
}

// nodes lowers everything inside n.
func (l *tsLowering) nodes(n *gts.Node) []Node {
	if n == nil {
		return nil
	}
	return l.all(l.named(n))
}

func (l *tsLowering) all(list []*gts.Node) []Node {
	var out []Node
	for _, c := range list {
		out = append(out, l.statements(c)...)
	}
	return out
}

// statements lowers a node that can hold several statements, such as
// const a = 1, b = 2.
func (l *tsLowering) statements(n *gts.Node) []Node {
	switch n.Type(l.lang) {
	case "lexical_declaration", "variable_declaration", "expression_statement":
		return l.nodes(n)
	case "ambient_declaration":
		out := l.nodes(n)
		for _, decl := range out {
			if a, ok := decl.(*Assign); ok {
				a.Elsewhere = true
			}
		}
		return out
	case "empty_statement":
		return nil
	}
	return []Node{l.node(n)}
}

func (l *tsLowering) optional(n *gts.Node) Node {
	if n == nil {
		return nil
	}
	return l.node(n)
}

// node lowers any statement, expression or type.
func (l *tsLowering) node(n *gts.Node) Node {
	for _, lower := range []func(*gts.Node) Node{l.value, l.literal, l.statement, l.written, l.operation} {
		if out := lower(n); out != nil {
			return out
		}
	}
	return &Group{Span: l.span(n), Inner: l.nodes(n)}
}

// value lowers the expressions that name, build or call something, and returns
// nil for any other node.
func (l *tsLowering) value(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case tsIdentifier, tsThis, "super", "import", tsShorthandPart:
		return &Name{Span: l.span(n), Text: l.text(n)}
	case "member_expression", "nested_identifier":
		return &Member{Span: l.span(n), Of: l.optional(l.field(n, tsObject)), Name: l.text(l.field(n, tsProperty))}
	case grammarParens:
		if inner := l.named(n); len(inner) == 1 {
			return l.node(inner[0])
		}
	case "call_expression":
		// The grammar reads "await f<T>(x)" as a call of "await f", so its callee
		// is an Operation.
		return l.call(n, l.field(n, "function"))
	case "new_expression":
		c := l.call(n, l.field(n, "constructor"))
		c.New = true
		return c
	case tsObject, "object_pattern", "array", "array_pattern":
		return &Collection{Span: l.span(n), Items: l.members(n)}
	case "pair", "pair_pattern", "enum_assignment":
		key := l.field(n, "key")
		if key == nil {
			key = l.field(n, tsName)
		}
		return &Pair{Span: l.span(n), Key: l.key(key), Value: l.optional(l.field(n, tsValue))}
	case "spread_element", tsRestPattern:
		s := &Spread{Span: l.span(n)}
		if inner := l.nodes(n); len(inner) == 1 {
			s.Of = inner[0]
		}
		return s
	case "arrow_function", "function_expression", "generator_function":
		return &Lambda{
			Span: l.span(n), Signature: l.signature(n), Body: l.body(n),
			TypeParams: l.typeParams(l.field(n, tsTypeParams)),
		}
	case "class":
		// Its name, if any, is known only inside it.
		def := l.class(n)
		def.Name = ""
		return def
	case "subscript_expression":
		return &Index{Span: l.span(n), Of: l.optional(l.field(n, tsObject)), At: l.optionals(l.field(n, "index"))}
	case "jsx_element", "jsx_self_closing_element":
		return l.element(n)
	}
	return nil
}

// optionals is optional for a list.
func (l *tsLowering) optionals(n *gts.Node) []Node { return appendNode(nil, l.optional(n)) }

func (l *tsLowering) call(n, callee *gts.Node) *Call {
	c := &Call{Span: l.span(n), Callee: l.optional(callee), TypeArgs: l.nodes(l.field(n, tsTypeArguments))}
	switch args := l.field(n, tsArguments); {
	case args == nil:
	case args.Type(l.lang) == tsArguments:
		c.Args = l.nodes(args)
	default:
		// gql`text` has no list around its one argument.
		c.Args = []Node{l.node(args)}
	}
	return c
}

// key lowers a field's name in an object: a Literal, or the expression in [x].
func (l *tsLowering) key(n *gts.Node) Node {
	if n == nil {
		return nil
	}
	name, computed := l.memberName(n)
	switch {
	case computed != nil:
		return computed
	case n.Type(l.lang) == tsStringNode:
		return l.str(n)
	}
	return &Literal{Span: l.span(n), Value: name}
}

// memberName reads the name of a field or method, with the expression that
// gives it when it is written as [x].
func (l *tsLowering) memberName(n *gts.Node) (string, Node) {
	if n == nil {
		return "", nil
	}
	if n.Type(l.lang) == "computed_property_name" {
		if inner := l.nodes(n); len(inner) == 1 {
			return l.text(n), inner[0]
		}
	}
	return l.text(n), nil
}

// members lowers what an object, a pattern, a class or a record type holds.
func (l *tsLowering) members(n *gts.Node) []Node {
	if n == nil {
		return nil
	}
	var out, decorators []Node
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case tsDecorator:
			decorators = append(decorators, l.nodes(c)...)
		case tsMethod, tsAbstractMethod, tsMethodSig:
			fn := l.function(c)
			fn.Decorators, decorators = decorators, nil
			out = append(out, fn)
		case tsClassField, tsPropertySig:
			f := l.classField(c)
			f.Decorators, decorators = append(decorators, f.Decorators...), nil
			out = append(out, f)
		case "shorthand_property_identifier", tsShorthandPart:
			out = append(out, l.shorthand(c, &Name{Span: l.span(c), Text: l.text(c)}))
		case "object_assignment_pattern":
			target := l.assignPart(c)
			out = append(out, l.shorthand(l.field(c, tsLeft), target))
		default:
			out = append(out, l.node(c))
		}
	}
	return append(out, decorators...)
}

// shorthand lowers { a } to the pair of its name and what the name stands for.
func (l *tsLowering) shorthand(name *gts.Node, value Node) Node {
	if name == nil {
		return value
	}
	return &Pair{Span: value.Source(), Key: &Literal{Span: l.span(name), Value: l.text(name)}, Value: value}
}

func (l *tsLowering) classField(n *gts.Node) *Field {
	name, computed := l.memberName(l.field(n, tsName))
	return &Field{
		Span: l.span(n), Names: []string{name}, Computed: computed, Decorators: l.decorators(n),
		Type: l.optional(l.field(n, tsType)), Value: l.optional(l.field(n, tsValue)),
	}
}

// decorators lowers the decorators written inside n.
func (l *tsLowering) decorators(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		if c.Type(l.lang) == tsDecorator {
			out = append(out, l.nodes(c)...)
		}
	}
	return out
}

func (l *tsLowering) function(n *gts.Node) *Func {
	name, computed := l.memberName(l.field(n, tsName))
	return &Func{
		Span: l.span(n), Name: name, Computed: computed, Signature: l.signature(n),
		TypeParams: l.typeParams(l.field(n, tsTypeParams)), Decorators: l.decorators(n),
		Abstract: n.Type(l.lang) == tsAbstractMethod, Body: l.body(n),
	}
}

// body lowers a function's body. The one expression of an arrow function is a
// Group that is no Block.
func (l *tsLowering) body(n *gts.Node) *Group {
	body := l.field(n, tsBody)
	switch {
	case body == nil:
		return nil
	case body.Type(l.lang) == tsStatementBlock:
		return l.block(body)
	}
	return &Group{Span: l.span(body), Inner: []Node{l.node(body)}}
}

func (l *tsLowering) block(n *gts.Node) *Group {
	return &Group{Span: l.span(n), Inner: l.nodes(n), Block: true}
}

func (l *tsLowering) signature(n *gts.Node) Signature {
	var s Signature
	if list := l.field(n, tsParams); list != nil {
		s.Params = l.params(list)
	}
	if one := l.field(n, "parameter"); one != nil {
		// x => y has no list around its one parameter.
		s.Params = []*Param{{Span: l.span(one), Names: []string{l.text(one)}}}
	}
	if result := l.field(n, "return_type"); result != nil {
		s.Results = []*Param{{Span: l.span(result), Type: l.node(result)}}
	}
	return s
}

func (l *tsLowering) params(list *gts.Node) []*Param {
	var out []*Param
	for _, n := range l.named(list) {
		out = append(out, l.param(n))
	}
	return out
}

func (l *tsLowering) param(n *gts.Node) *Param {
	p := &Param{
		Span: l.span(n), Decorators: l.decorators(n),
		Type: l.optional(l.field(n, tsType)), Default: l.optional(l.field(n, tsValue)),
	}
	for i := range n.ChildCount() {
		switch n.Child(i).Type(l.lang) {
		case "accessibility_modifier", "override_modifier", "readonly":
			p.Keeps = true
		}
	}
	name := l.field(n, "pattern")
	if name == nil {
		name = l.field(n, tsName)
	}
	if name != nil && name.Type(l.lang) == tsRestPattern {
		p.Rest = true
		if inner := l.named(name); len(inner) == 1 {
			name = inner[0]
		}
	}
	switch {
	case name == nil:
	case name.Type(l.lang) == tsIdentifier, name.Type(l.lang) == tsThis:
		p.Names = []string{l.text(name)}
	default:
		p.Pattern = l.node(name)
	}
	return p
}

func (l *tsLowering) class(n *gts.Node) *TypeDef {
	def := &TypeDef{
		Span: l.span(n), Statement: l.span(n), Name: l.text(l.field(n, tsName)),
		TypeParams: l.typeParams(l.field(n, tsTypeParams)), Decorators: l.decorators(n),
	}
	for _, c := range l.named(n) {
		if c.Type(l.lang) != "class_heritage" {
			continue
		}
		for _, clause := range l.named(c) {
			def.Bases = append(def.Bases, l.bases(clause)...)
		}
	}
	def.Body = &Group{Span: def.Span, Block: true}
	if body := l.field(n, tsBody); body != nil {
		def.Body.Span, def.Body.Inner = l.span(body), l.members(body)
	}
	return def
}

// bases lowers extends Base<T> or implements A, B.
func (l *tsLowering) bases(clause *gts.Node) []Node {
	args := l.field(clause, tsTypeArguments)
	if args == nil {
		return l.nodes(clause)
	}
	return []Node{&Index{Span: l.span(clause), Of: l.optional(l.field(clause, tsValue)), At: l.nodes(args)}}
}

// element lowers a JSX element to its component, attributes and children.
func (l *tsLowering) element(n *gts.Node) Node {
	out := &Collection{Span: l.span(n)}
	open := l.field(n, "open_tag")
	if open == nil {
		open = n
	}
	out.Type = l.optional(l.field(open, tsName))
	for i := range open.ChildCount() {
		if c := open.Child(i); c.IsNamed() && open.FieldNameForChild(i, l.lang) == "attribute" {
			out.Items = append(out.Items, l.attribute(c))
		}
	}
	out.Items = append(out.Items, l.nodes(l.field(open, tsTypeArguments))...)
	if open == n {
		return out
	}
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && !l.extra(c) && n.FieldNameForChild(i, l.lang) == "" {
			out.Items = append(out.Items, l.node(c))
		}
	}
	return out
}

func (l *tsLowering) attribute(n *gts.Node) Node {
	parts := l.named(n)
	if n.Type(l.lang) != "jsx_attribute" || len(parts) == 0 {
		return l.node(n)
	}
	p := &Pair{Span: l.span(n), Key: &Literal{Span: l.span(parts[0]), Value: l.text(parts[0])}}
	if len(parts) > 1 {
		p.Value = l.node(parts[1])
	}
	return p
}
