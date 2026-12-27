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

// Read lowers one Go file. Source with syntax errors gives a File marked
// Incomplete; an error means there is no usable tree at all.
func (r *GoReader) Read(src []byte) (*File, error) {
	tree, err := r.parser.ParseStrict(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInternal, "meaning.GoReader.Read", "parse go source")
	}
	root := tree.RootNode()
	if root == nil {
		return nil, terrors.New(terrors.CodeInternal, "meaning.GoReader.Read", "go source has no syntax tree")
	}
	l := goLowering{lang: r.lang, src: src, imports: map[string]string{}}
	return l.file(root), nil
}

// goRestParam is the grammar's node for a parameter written with "...".
const goRestParam = "variadic_parameter_declaration"

// goLowering turns the Go grammar's nodes into shapes. Every name of a Go
// grammar node stays in this file.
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
			if names := l.named(n); len(names) > 0 {
				f.Package = l.text(names[0])
			}
			break
		}
		if n.Type(l.lang) == "comment" && isGoGeneratedHeader(l.text(n)) {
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
	return f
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
	importPath := goUnquote(l.text(l.field(n, "path")))
	if importPath == "" {
		return
	}
	imp := &Import{Span: l.span(n), Path: importPath, Name: goImportName(importPath)}
	if name := l.field(n, "name"); name != nil {
		imp.Name, imp.Alias = l.text(name), true
	}
	f.Imports = append(f.Imports, imp)
	// A blank import has no name to use, and a dot import's names look local.
	if imp.Name != "_" && imp.Name != "." {
		l.imports[imp.Name] = imp.Path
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
	case "identifier", "field_identifier", "package_identifier", "blank_identifier", "label_name", "iota":
		return &Name{Span: l.span(n), Text: l.text(n)}
	case "interpreted_string_literal", "raw_string_literal":
		return l.literal(n, LiteralString)
	case "rune_literal":
		return l.literal(n, LiteralChar)
	case "int_literal", "float_literal", "imaginary_literal":
		return l.literal(n, LiteralNumber)
	case "true", "false":
		return l.literal(n, LiteralBool)
	case "nil":
		return l.literal(n, LiteralNull)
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
	for callee != nil && callee.Type(l.lang) == "pointer_type" {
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
		out = &Group{Span: star, Inner: []Node{out}}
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
	}
	if callee != nil && callee.Type(l.lang) == "generic_type" {
		if types := l.field(callee, "type_arguments"); types != nil {
			c.TypeArgs = l.nodes(types)
		}
		callee = l.field(callee, "type")
	}
	switch {
	case callee == nil:
	case callee.Type(l.lang) == "qualified_type":
		c.Callee = l.member(callee, l.field(callee, "package"), l.field(callee, "name"))
	case callee.Type(l.lang) == "type_identifier":
		c.Callee = &Name{Span: l.span(callee), Text: l.text(callee)}
	default:
		c.Callee = l.node(callee)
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
		t.Form, t.Name = FormNamed, l.text(n)
	case "qualified_type":
		t.Form, t.Name = FormNamed, l.text(l.field(n, "name"))
		t.From = l.imports[l.text(l.field(n, "package"))]
	case "generic_type":
		if base, ok := l.optional(l.field(n, "type")).(*Type); ok {
			t.Form, t.Name, t.From = base.Form, base.Name, base.From
		}
		if args := l.field(n, "type_arguments"); args != nil {
			t.Inner = l.nodes(args)
		}
	case "pointer_type":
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
	case "array_type", "implicit_length_array_type", "slice_type", "map_type", "channel_type", "negated_type":
		t.Inner = l.nodes(n)
	default:
		return nil
	}
	return t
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
	lit := &Literal{Span: l.span(n), Kind: kind, Value: l.text(n)}
	if kind == LiteralString || kind == LiteralChar {
		lit.Value = goUnquote(lit.Value)
	}
	return lit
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

// nodes lowers everything inside n. A grouped declaration such as
// const ( ... ) gives one node for each definition.
func (l *goLowering) nodes(n *gts.Node) []Node {
	var out []Node
	for _, c := range l.named(n) {
		switch c.Type(l.lang) {
		case "const_declaration", "var_declaration", "type_declaration":
			out = append(out, l.specs(c)...)
		default:
			out = append(out, l.node(c))
		}
	}
	return out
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
		if c := n.Child(i); c.IsNamed() && c.Type(l.lang) != "comment" {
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
