package meaning

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	golang "github.com/odvcencio/gotreesitter/grammars/go"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// GoReader lowers Go files. It reuses one parser, so it must not be shared
// between goroutines.
type GoReader struct {
	lang   *gts.Language
	parser *gts.Parser
}

// NewGoReader returns a reader for Go source.
func NewGoReader() *GoReader {
	lang := golang.Language()
	return &GoReader{lang: lang, parser: gts.NewParser(lang)}
}

// maxGrammarSource is the largest file, in bytes, that goes through the grammar.
// Its parser needs gigabytes for the largest generated files.
const maxGrammarSource = 512 << 10

// Read lowers one Go file. Very large files, and the few valid files that the
// grammar cannot read, go through Go's own parser instead. Source that Go's parser rejects too gives its
// error, beside what the grammar made of the file, if anything, marked Incomplete.
func (r *GoReader) Read(src []byte) (*File, error) {
	var f *File
	if len(src) <= maxGrammarSource {
		if f = r.readTree(src); f != nil && !f.Incomplete {
			return f, nil
		}
	}
	whole, err := readWithGoParser(src)
	if err != nil {
		return f, terrors.Wrap(err, terrors.CodeInvalid, "meaning.GoReader.Read", "parse go source")
	}
	return whole, nil
}

// readTree lowers a file through the grammar, or returns nil when the parser
// gave up on it.
func (r *GoReader) readTree(src []byte) *File {
	tree, err := r.parser.ParseStrict(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil || tree.RootNode() == nil {
		return nil
	}
	l := goLowering{lang: r.lang, src: src, imports: map[string]string{}}
	f := l.file(tree.RootNode())
	linkGoNames(f)
	return f
}

// Grammar nodes that several lowerings ask for.
const (
	goRestParam = "variadic_parameter_declaration" // a parameter written with "...".
	goComment   = "comment"

	goIdentifier = "identifier"
	goIndex      = "index_expression"
	goGeneric    = "generic_type"
	goPointer    = "pointer_type"
	goChannel    = "channel_type"
)

// Go's predeclared values, which are also node types in the grammar.
const (
	goNil   = "nil"
	goTrue  = "true"
	goFalse = "false"
)

// goLowering turns the Go grammar's nodes into shapes. Every name of a Go
// grammar node stays in this file and golang_brackets.go.
type goLowering struct {
	lang    *gts.Language
	src     []byte
	imports map[string]string // name in the file to import path
}

func (l *goLowering) file(root *gts.Node) *File {
	f := &File{Incomplete: root.HasErrorOrMissing()}
	// Comments are extras that can sit anywhere, so the header is looked for
	// among everything ahead of the package clause.
	for i := range root.ChildCount() {
		n := root.Child(i)
		if n.Type(l.lang) == "package_clause" {
			f.Clause = l.span(n)
			if names := l.named(n); len(names) > 0 {
				f.Package = l.text(names[0])
			}
			break
		}
		if n.Type(l.lang) == goComment && isGoGeneratedHeader(l.text(n)) {
			f.Generated = true
		}
	}
	decls := l.named(root)
	for _, n := range decls {
		if n.Type(l.lang) == "import_declaration" {
			l.addImports(f, n)
		}
	}
	for _, n := range decls {
		switch n.Type(l.lang) {
		case "package_clause", "import_declaration":
		case "const_declaration", "var_declaration", "type_declaration":
			f.Decls = append(f.Decls, l.specs(n)...)
		default:
			f.Decls = append(f.Decls, l.node(n))
		}
	}
	runs := goCommentRuns{src: l.src}
	l.comments(root, &runs)
	f.Comments = runs.runs
	return f
}

// comments collects the comments among n's children, and among those of the
// definitions n groups.
func (l *goLowering) comments(n *gts.Node, runs *goCommentRuns) {
	for i := range n.ChildCount() {
		c := n.Child(i)
		switch c.Type(l.lang) {
		case "const_declaration", "var_declaration", "type_declaration", "var_spec_list":
			l.comments(c, runs)
		case goComment:
			runs.add(l.span(c), l.text(c))
		}
	}
}

// goCommentRuns joins comments into runs. Go calls comments a run when each
// starts no later than the line after the one before it ends; comments that
// follow code on their line only run on within that line.
type goCommentRuns struct {
	src  []byte
	runs []*Comment
}

func (r *goCommentRuns) add(s Span, text string) {
	text = strings.TrimRight(text, "\r")
	if len(r.runs) > 0 {
		last, gap := r.runs[len(r.runs)-1], 1
		if last.Trailing {
			gap = 0
		}
		if s.FirstLine <= last.LastLine+gap && strings.TrimSpace(string(r.src[last.End:s.Start])) == "" {
			last.Texts = append(last.Texts, text)
			last.End, last.LastLine = s.End, s.LastLine
			return
		}
	}
	before := string(r.src[:s.Start])
	before = before[strings.LastIndexByte(before, '\n')+1:]
	r.runs = append(r.runs, &Comment{Span: s, Texts: []string{text}, Trailing: strings.TrimSpace(before) != ""})
}

// isGoGeneratedHeader follows https://go.dev/s/generatedcode, which looks at
// each line of a comment.
func isGoGeneratedHeader(comment string) bool {
	for line := range strings.SplitSeq(strings.ReplaceAll(comment, "\r", ""), "\n") {
		if rest, ok := strings.CutPrefix(line, "// Code generated "); ok && strings.HasSuffix(rest, " DO NOT EDIT.") {
			return true
		}
	}
	return false
}

func (l *goLowering) addImports(f *File, n *gts.Node) {
	if n.Type(l.lang) != "import_spec" {
		for _, c := range l.named(n) {
			l.addImports(f, c)
		}
		return
	}
	addGoImport(f, l.imports, l.span(n), l.text(l.field(n, "path")), l.text(l.field(n, "name")))
}

// addGoImport adds an import; name is "" when the file gives it no alias.
func addGoImport(f *File, imports map[string]string, span Span, quoted, name string) {
	importPath := goUnquote(quoted)
	if importPath == "" {
		return
	}
	imp := &Import{Span: span, Path: importPath, Name: goImportName(importPath)}
	if name != "" {
		imp.Name, imp.Alias = name, true
	}
	f.Imports = append(f.Imports, imp)
	// A blank import has no name to use, and a dot import's names look local.
	if imp.Name != "_" && imp.Name != "." {
		imports[imp.Name] = imp.Path
	}
}

var goMajorVersion = regexp.MustCompile(`^v\d+$`)

// goImportName guesses the package name of an import without an alias: the
// last path segment, without a major version or a go- prefix.
func goImportName(importPath string) string {
	base := path.Base(importPath)
	if goMajorVersion.MatchString(base) {
		base = path.Base(path.Dir(importPath))
	}
	if i := strings.Index(base, ".v"); i > 0 {
		base = base[:i]
	}
	return strings.TrimPrefix(base, "go-")
}

// node lowers any statement, expression or declaration.
func (l *goLowering) node(n *gts.Node) Node {
	if t := l.typ(n); t != nil {
		return t
	}
	switch n.Type(l.lang) {
	case "function_declaration", "method_declaration", "method_elem":
		return l.function(n)
	case "func_literal":
		return &Lambda{Span: l.span(n), Signature: l.signature(n), Body: l.body(n)}
	case "type_spec", "type_alias":
		return &TypeDef{
			Span: l.span(n), Name: l.text(l.field(n, "name")),
			TypeParams: l.params(l.field(n, "type_parameters")), Type: l.optional(l.field(n, "type")),
		}
	case "const_spec", "var_spec":
		return l.values(n)
	case "call_expression", "type_conversion_expression":
		return l.call(n)
	case "selector_expression":
		return l.member(n, l.field(n, "operand"), l.field(n, "field"))
	case "parenthesized_expression", "variadic_argument", "literal_element", "expression_statement":
		// These only wrap an expression.
		if inner := l.named(n); len(inner) == 1 {
			return l.node(inner[0])
		}
	case "parameter_declaration", goRestParam, "type_parameter_declaration":
		return l.param(n)
	case goIdentifier, "field_identifier", "package_identifier", "blank_identifier", "iota":
		return &Name{Span: l.span(n), Text: l.text(n)}
	case "interpreted_string_literal", "raw_string_literal":
		return l.literal(n, LiteralString)
	case "rune_literal":
		return l.literal(n, LiteralChar)
	case "int_literal", "float_literal", "imaginary_literal":
		return l.literal(n, LiteralNumber)
	case goTrue, goFalse:
		return l.literal(n, LiteralBool)
	case goNil:
		return l.literal(n, LiteralNull)
	}
	if s := l.statement(n); s != nil {
		return s
	}
	return l.group(n)
}

// statement lowers the shapes that say what code does, and returns nil for any
// other node.
func (l *goLowering) statement(n *gts.Node) Node {
	switch n.Type(l.lang) {
	case "short_var_declaration", "assignment_statement", "range_clause", "receive_statement":
		return l.assign(n)
	case "return_statement":
		return &Return{Span: l.span(n), Values: l.nodes(n)}
	case "expression_switch_statement", "type_switch_statement":
		return l.branch(n)
	case "expression_case", "type_case", "default_case", "communication_case":
		return l.branchCase(n)
	case "go_statement":
		b := &Background{Span: l.span(n)}
		if inner := l.nodes(n); len(inner) == 1 {
			b.Call = inner[0]
		}
		return b
	case "send_statement", "select_statement":
		return &Channel{Span: l.span(n), Inner: l.nodes(n)}
	case "unary_expression":
		return l.unary(n)
	case "type_assertion_expression":
		return &Assertion{Span: l.span(n), Value: l.optional(l.field(n, "operand")), Type: l.optional(l.field(n, "type"))}
	case "composite_literal":
		c := &Collection{Span: l.span(n), Type: l.optional(l.field(n, "type"))}
		if body := l.field(n, "body"); body != nil {
			c.Items = l.nodes(body)
		}
		return c
	case goIndex:
		return &Group{Span: l.span(n), Inner: []Node{l.value(l.field(n, "operand")), l.value(l.field(n, "index"))}}
	case "type_instantiation_expression":
		return l.instance(n, l.named(n))
	case "literal_value":
		return &Collection{Span: l.span(n), Items: l.nodes(n)}
	case "keyed_element":
		return &Pair{Span: l.span(n), Key: l.optional(l.field(n, "key")), Value: l.optional(l.field(n, "value"))}
	case "block", "if_statement", "for_statement":
		g := l.group(n)
		g.Scope = true
		return g
	}
	return nil
}

func (l *goLowering) assign(n *gts.Node) Node {
	left, right := l.field(n, "left"), l.field(n, "right")
	declares := l.hasToken(n, ":=")
	if left == nil && right != nil && n.Type(l.lang) == "receive_statement" {
		return l.node(right)
	}
	if left == nil || right == nil || !declares && !l.hasToken(n, "=") {
		return l.group(n)
	}
	return &Assign{
		Span: l.span(n), Targets: l.list(left), Values: l.list(right),
		Declares: declares, Each: n.Type(l.lang) == "range_clause",
	}
}

func (l *goLowering) branch(n *gts.Node) *Switch {
	s := &Switch{Span: l.span(n), Init: l.optional(l.field(n, "initializer")), On: l.optional(l.field(n, "value"))}
	if n.Type(l.lang) == "type_switch_statement" {
		span := l.guard(n)
		s.On = &Assertion{Span: span, Value: s.On}
		if alias := l.field(n, "alias"); alias != nil {
			start := l.span(alias)
			s.On = &Assign{
				Span:    Span{Start: start.Start, End: span.End, FirstLine: start.FirstLine, LastLine: span.LastLine},
				Targets: l.list(alias), Values: []Node{s.On}, Declares: true,
			}
		}
	}
	for _, c := range l.named(n) {
		if one, ok := l.statement(c).(*Case); ok {
			s.Cases = append(s.Cases, one)
		}
	}
	return s
}

// guard is the span of the value.(type) in a type switch, which the grammar
// gives no node of its own.
func (l *goLowering) guard(n *gts.Node) Span {
	span := l.span(n)
	if value := l.field(n, "value"); value != nil {
		start := l.span(value)
		span.Start, span.FirstLine = start.Start, start.FirstLine
	}
	for i := range n.ChildCount() {
		if c := n.Child(i); c.Type(l.lang) == ")" {
			end := l.span(c)
			span.End, span.LastLine = end.End, end.LastLine
		}
	}
	return span
}

func (l *goLowering) branchCase(n *gts.Node) *Case {
	c := &Case{Span: l.span(n)}
	for i := range n.ChildCount() {
		part := n.Child(i)
		if part.Type(l.lang) == ":" {
			c.endWith(l.span(part))
		}
		if !part.IsNamed() || part.Type(l.lang) == goComment {
			continue
		}
		switch n.FieldNameForChild(i, l.lang) {
		case "value", "type":
			c.Values = append(c.Values, l.list(part)...)
		default:
			c.Body = append(c.Body, l.list(part)...)
			if list := l.named(part); part.Type(l.lang) == "statement_list" && len(list) > 0 {
				part = list[len(list)-1]
			}
			c.endWith(l.span(part))
		}
	}
	return c
}

// endWith ends the case with one of its parts: the grammar runs a case on to
// the start of the next line.
func (c *Case) endWith(s Span) { c.End, c.LastLine = s.End, s.LastLine }

func (l *goLowering) unary(n *gts.Node) Node {
	operand := l.optional(l.field(n, "operand"))
	switch {
	case l.hasToken(n, "&"):
		return &Pointer{Span: l.span(n), Of: operand, Address: true}
	case l.hasToken(n, "*"):
		return &Pointer{Span: l.span(n), Of: operand}
	case l.hasToken(n, "<-"):
		return &Channel{Span: l.span(n), Inner: appendNode(nil, operand)}
	}
	return l.group(n)
}

func (l *goLowering) function(n *gts.Node) *Func {
	fn := &Func{
		Span: l.span(n), Name: l.text(l.field(n, "name")), Signature: l.signature(n),
		TypeParams: l.params(l.field(n, "type_parameters")), Body: l.body(n),
	}
	if recv := l.params(l.field(n, "receiver")); len(recv) > 0 {
		fn.Receiver = recv[0]
	}
	return fn
}

func (l *goLowering) signature(n *gts.Node) Signature {
	sig := Signature{Params: l.params(l.field(n, "parameters"))}
	switch result := l.field(n, "result"); {
	case result == nil:
	case result.Type(l.lang) == "parameter_list":
		sig.Results = l.params(result)
	default:
		sig.Results = []*Param{{Span: l.span(result), Type: l.node(result)}}
	}
	return sig
}

func (l *goLowering) params(list *gts.Node) []*Param {
	if list == nil {
		return nil
	}
	var out []*Param
	for _, n := range l.named(list) {
		switch n.Type(l.lang) {
		case "parameter_declaration", goRestParam, "type_parameter_declaration":
			out = append(out, l.param(n))
		}
	}
	return out
}

func (l *goLowering) param(n *gts.Node) *Param {
	return &Param{
		Span: l.span(n), Names: l.names(n), Type: l.optional(l.field(n, "type")),
		Rest: n.Type(l.lang) == goRestParam,
	}
}

func (l *goLowering) body(n *gts.Node) *Group {
	if body := l.field(n, "body"); body != nil {
		return l.group(body)
	}
	return nil
}

func (l *goLowering) values(n *gts.Node) *ValueDef {
	def := &ValueDef{
		Span: l.span(n), Names: l.names(n), Constant: n.Type(l.lang) == "const_spec",
		Type: l.optional(l.field(n, "type")),
	}
	if values := l.field(n, "value"); values != nil {
		def.Values = l.nodes(values)
	}
	return def
}

// call lowers a call or conversion. The grammar reads *(*T)(p) as a conversion
// to the type *(*T), but Go reads it as the value behind (*T)(p): a conversion
// to a pointer needs parentheses, so a bare star always belongs to the result.
func (l *goLowering) call(n *gts.Node) Node {
	span, callee := l.span(n), l.callee(n)
	stars := []Span{}
	for callee != nil && callee.Type(l.lang) == goPointer {
		inner := l.named(callee)
		if len(inner) != 1 {
			break
		}
		stars = append(stars, span)
		callee = inner[0]
		start := l.span(callee)
		span.Start, span.FirstLine = start.Start, start.FirstLine
	}
	var out Node = l.callOf(n, callee, span)
	for _, star := range slices.Backward(stars) {
		out = &Pointer{Span: star, Of: out}
	}
	return out
}

func (l *goLowering) callee(n *gts.Node) *gts.Node {
	if fn := l.field(n, "function"); fn != nil {
		return fn
	}
	return l.field(n, "type")
}

// callOf lowers the call of callee that n holds. The grammar reads f[T](x) as a
// conversion to the type f[T] and f[T](x, y) as a call; both become a Call of f.
func (l *goLowering) callOf(n, callee *gts.Node, span Span) *Call {
	c := &Call{Span: span}
	if args := l.field(n, "arguments"); args != nil {
		c.Args = l.nodes(args)
	} else if operand := l.field(n, "operand"); operand != nil {
		c.Args = []Node{l.node(operand)}
	}
	if types := l.field(n, "type_arguments"); types != nil {
		c.TypeArgs = l.nodes(types)
	} else if callee != nil {
		callee, c.TypeArgs = l.typeArgs(callee)
	}
	if callee != nil {
		c.Callee = l.value(callee)
	}
	return c
}

func (l *goLowering) member(n, of, name *gts.Node) *Member {
	m := &Member{Span: l.span(n), Of: l.optional(of), Name: l.text(name)}
	if base, ok := m.Of.(*Name); ok {
		base.From = l.imports[base.Text]
	}
	return m
}

// typ lowers a node that can only be a type, and returns nil for any other.
func (l *goLowering) typ(n *gts.Node) Node {
	t := &Type{Span: l.span(n)}
	switch n.Type(l.lang) {
	case "type_identifier":
		if l.text(n) == goNil { // a case of a type switch.
			return l.literal(n, LiteralNull)
		}
		t.Form, t.Name = FormNamed, l.text(n)
	case "qualified_type":
		t.Form, t.Name = FormNamed, l.text(l.field(n, "name"))
		pkg := l.field(n, "package")
		t.Package = &Name{Span: l.span(n), Text: l.text(pkg), From: l.imports[l.text(pkg)]}
		t.From = t.Package.From
	case goGeneric:
		if base, ok := l.optional(l.field(n, "type")).(*Type); ok {
			t.Form, t.Name, t.From, t.Package = base.Form, base.Name, base.From, base.Package
		}
		if args := l.field(n, "type_arguments"); args != nil {
			t.Inner = l.nodes(args)
		}
	case goPointer:
		t.Form, t.Inner = FormPointer, l.nodes(n)
	case "struct_type":
		t.Form = FormRecord
		for _, list := range l.named(n) {
			t.Inner = append(t.Inner, l.fields(list)...)
		}
	case "interface_type":
		t.Form, t.Inner = FormInterface, l.nodes(n)
	case "function_type":
		sig := l.signature(n)
		t.Inner = sig.appendTo(nil)
	case "parenthesized_type", "type_elem", "type_constraint":
		// One type inside is that type; several are a union.
		if inner := l.named(n); len(inner) == 1 {
			return l.node(inner[0])
		}
		t.Inner = l.nodes(n)
	case "slice_type":
		t.Form, t.Inner = FormList, l.nodes(n)
	case "map_type":
		t.Form, t.Inner = FormMap, l.nodes(n)
	case goChannel:
		t.Inner = l.nodes(n)
		l.settleArrow(t, l.field(n, "value"))
	case "array_type", "implicit_length_array_type", "negated_type":
		t.Inner = l.nodes(n)
	default:
		return nil
	}
	return t
}

// settleArrow gives the arrow in chan<- chan T to the first chan: the grammar
// can read the type as chan (<-chan T).
func (l *goLowering) settleArrow(outer *Type, value *gts.Node) {
	if value == nil || value.Type(l.lang) != goChannel || len(outer.Inner) != 1 {
		return
	}
	inner, ok := outer.Inner[0].(*Type)
	if ok && strings.TrimSpace(string(l.src[outer.Start:inner.Start])) == "chan" {
		inner.Start += max(strings.Index(l.text(value), "chan"), 0)
	}
}

func (l *goLowering) fields(list *gts.Node) []Node {
	var out []Node
	for _, n := range l.named(list) {
		if n.Type(l.lang) != "field_declaration" {
			out = append(out, l.node(n))
			continue
		}
		f := &Field{Span: l.span(n), Names: l.names(n), Type: l.optional(l.field(n, "type"))}
		if f.Embedded() && l.hasToken(n, "*") {
			// The grammar leaves an embedded field's star outside its type.
			f.Type = &Type{Span: f.Span, Form: FormPointer, Inner: appendNode(nil, f.Type)}
		}
		if tag := l.field(n, "tag"); tag != nil {
			f.Tag = l.literal(tag, LiteralString)
		}
		out = append(out, f)
	}
	return out
}

func (l *goLowering) literal(n *gts.Node, kind LiteralKind) *Literal {
	return newGoLiteral(l.span(n), kind, l.text(n))
}

func newGoLiteral(span Span, kind LiteralKind, text string) *Literal {
	if kind == LiteralString || kind == LiteralChar {
		text = goUnquote(text)
	}
	return &Literal{Span: span, Kind: kind, Value: text}
}

// goUnquote returns quoted text as it stands when it is not valid Go.
func goUnquote(quoted string) string {
	if value, err := strconv.Unquote(quoted); err == nil {
		return value
	}
	return quoted
}

func (l *goLowering) group(n *gts.Node) *Group {
	return &Group{Span: l.span(n), Inner: l.nodes(n)}
}

// nodes lowers everything inside n.
func (l *goLowering) nodes(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		out = append(out, l.list(c)...)
	}
	return out
}

// list lowers one node, or each part of a node that only lists others. A
// grouped declaration such as const ( ... ) gives one node for each definition.
func (l *goLowering) list(n *gts.Node) []Node {
	switch n.Type(l.lang) {
	case "const_declaration", "var_declaration", "type_declaration":
		return l.specs(n)
	case "statement_list", "expression_list", "for_clause":
		return l.nodes(n)
	}
	return []Node{l.node(n)}
}

func (l *goLowering) specs(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		if c.Type(l.lang) == "var_spec_list" {
			out = append(out, l.specs(c)...)
			continue
		}
		out = append(out, l.node(c))
	}
	for _, def := range out {
		switch d := def.(type) {
		case *TypeDef:
			d.Statement = l.span(n)
		case *ValueDef:
			d.Statement = l.span(n)
		}
	}
	return out
}

func (l *goLowering) optional(n *gts.Node) Node {
	if n == nil {
		return nil
	}
	return l.node(n)
}

// named returns the children that carry meaning: no punctuation, no comments.
func (l *goLowering) named(n *gts.Node) []*gts.Node {
	var out []*gts.Node
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && c.Type(l.lang) != goComment {
			out = append(out, c)
		}
	}
	return out
}

func (l *goLowering) names(n *gts.Node) []string {
	var out []string
	for i := range n.ChildCount() {
		if c := n.Child(i); c.IsNamed() && n.FieldNameForChild(i, l.lang) == "name" {
			out = append(out, l.text(c))
		}
	}
	return out
}

func (l *goLowering) hasToken(n *gts.Node, token string) bool {
	for i := range n.ChildCount() {
		if c := n.Child(i); !c.IsNamed() && c.Type(l.lang) == token {
			return true
		}
	}
	return false
}

func (l *goLowering) field(n *gts.Node, name string) *gts.Node {
	return n.ChildByFieldName(name, l.lang)
}

func (l *goLowering) text(n *gts.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(l.src)
}

func (l *goLowering) span(n *gts.Node) Span {
	return Span{
		Start: int(n.StartByte()), End: int(n.EndByte()),
		FirstLine: int(n.StartPoint().Row) + 1, LastLine: int(n.EndPoint().Row) + 1,
	}
}
