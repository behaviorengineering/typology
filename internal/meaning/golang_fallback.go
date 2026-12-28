package meaning

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
)

// readWithGoParser lowers a file through Go's own parser, into the same shapes
// as goLowering. It serves the few valid files that the grammar cannot read.
func readWithGoParser(src []byte) (*File, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err //nolint:wrapcheck // Read wraps it.
	}
	l := astLowering{file: fset.File(parsed.FileStart), src: src, imports: map[string]string{}}
	f := l.lower(parsed)
	linkGoNames(f)
	return f, nil
}

// astLowering turns go/ast nodes into shapes.
type astLowering struct {
	file    *token.File
	src     []byte
	imports map[string]string // name in the file to import path
}

func (l *astLowering) lower(parsed *ast.File) *File {
	f := &File{Package: parsed.Name.Name, Clause: l.between(parsed.Package, parsed.Name.End())}
	for _, spec := range parsed.Imports {
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name
		}
		addGoImport(f, l.imports, l.span(spec), spec.Path.Value, name)
	}
	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			f.Decls = append(f.Decls, l.function(d))
		case *ast.GenDecl:
			f.Decls = append(f.Decls, l.specs(d)...)
		}
	}
	runs := goCommentRuns{src: l.src}
	for _, group := range parsed.Comments {
		for _, c := range group.List {
			span := l.span(c)
			text := string(l.src[span.Start:span.End])
			f.Generated = f.Generated || c.Pos() < parsed.Package && isGoGeneratedHeader(text)
			if !insideDefinition(parsed, c) {
				runs.add(span, text)
			}
		}
	}
	f.Comments = runs.runs
	return f
}

// insideDefinition reports a comment that File.Comments leaves out.
func insideDefinition(parsed *ast.File, c *ast.Comment) bool {
	within := func(n ast.Node) bool { return n.Pos() <= c.Pos() && c.Pos() < n.End() }
	return slices.ContainsFunc(parsed.Decls, func(decl ast.Decl) bool {
		if !within(decl) {
			return false
		}
		group, ok := decl.(*ast.GenDecl)
		return !ok || group.Tok == token.IMPORT || slices.ContainsFunc(group.Specs, func(s ast.Spec) bool { return within(s) })
	})
}

func (l *astLowering) span(n ast.Node) Span { return l.between(n.Pos(), n.End()) }

func (l *astLowering) between(from, to token.Pos) Span {
	return Span{
		Start: l.file.Offset(from), End: l.file.Offset(to),
		FirstLine: l.file.PositionFor(from, false).Line, LastLine: l.file.PositionFor(to, false).Line,
	}
}

func (l *astLowering) function(d *ast.FuncDecl) *Func {
	fn := &Func{Span: l.span(d), Name: d.Name.Name, TypeParams: l.params(d.Type.TypeParams), Signature: l.signature(d.Type)}
	if recv := l.params(d.Recv); len(recv) > 0 {
		fn.Receiver = recv[0]
	}
	if d.Body != nil {
		fn.Body = l.body(d.Body)
	}
	return fn
}

func (l *astLowering) body(b *ast.BlockStmt) *Group {
	return &Group{Span: l.span(b), Inner: l.statements(b.List)}
}

func (l *astLowering) signature(t *ast.FuncType) Signature {
	return Signature{Params: l.params(t.Params), Results: l.params(t.Results)}
}

func (l *astLowering) params(list *ast.FieldList) []*Param {
	if list == nil {
		return nil
	}
	var out []*Param
	for _, field := range list.List {
		p := &Param{Span: l.span(field), Names: goIdentNames(field.Names)}
		typ := field.Type
		if rest, ok := typ.(*ast.Ellipsis); ok {
			p.Rest, typ = true, rest.Elt
		}
		p.Type = l.typ(typ)
		out = append(out, p)
	}
	return out
}

func goIdentNames(ids []*ast.Ident) []string {
	var out []string
	for _, id := range ids {
		out = append(out, id.Name)
	}
	return out
}

func (l *astLowering) specs(d *ast.GenDecl) []Node {
	var out []Node
	statement := l.span(d)
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			out = append(out, &TypeDef{
				Span: l.span(s), Name: s.Name.Name, TypeParams: l.params(s.TypeParams), Type: l.typ(s.Type), Statement: statement,
			})
		case *ast.ValueSpec:
			def := &ValueDef{
				Span: l.span(s), Names: goIdentNames(s.Names), Constant: d.Tok == token.CONST,
				Values: l.exprs(s.Values), Statement: statement,
			}
			if s.Type != nil {
				def.Type = l.typ(s.Type)
			}
			out = append(out, def)
		}
	}
	return out
}

// typ lowers an expression that stands where only a type can.
func (l *astLowering) typ(e ast.Expr) Node {
	t := &Type{Span: l.span(e)}
	switch v := e.(type) {
	case *ast.ParenExpr:
		return l.typ(v.X)
	case *ast.Ident:
		if v.Name == goNil { // a case of a type switch.
			return l.name(v)
		}
		t.Form, t.Name = FormNamed, v.Name
	case *ast.SelectorExpr:
		t.Form, t.Name = FormNamed, v.Sel.Name
		if pkg, ok := v.X.(*ast.Ident); ok {
			t.Package = &Name{Span: t.Span, Text: pkg.Name, From: l.imports[pkg.Name]}
			t.From = t.Package.From
		}
	case *ast.IndexExpr:
		return l.genericType(t, v.X, v.Index)
	case *ast.IndexListExpr:
		return l.genericType(t, v.X, v.Indices...)
	case *ast.StarExpr:
		t.Form, t.Inner = FormPointer, []Node{l.typ(v.X)}
	case *ast.StructType:
		t.Form, t.Inner = FormRecord, l.fields(v.Fields)
	case *ast.InterfaceType:
		t.Form, t.Inner = FormInterface, l.members(v.Methods)
	case *ast.FuncType:
		t.Inner = l.signature(v).appendTo(nil)
	case *ast.ArrayType:
		l.arrayType(t, v)
	case *ast.MapType:
		t.Form, t.Inner = FormMap, []Node{l.typ(v.Key), l.typ(v.Value)}
	case *ast.ChanType:
		t.Inner = []Node{l.typ(v.Value)}
	case *ast.UnaryExpr: // ~T
		t.Inner = []Node{l.typ(v.X)}
	case *ast.BinaryExpr: // A | B
		t.Inner = l.union(v)
	default:
		return l.expr(e)
	}
	return t
}

func (l *astLowering) genericType(t *Type, base ast.Expr, args ...ast.Expr) Node {
	if of, ok := l.typ(base).(*Type); ok {
		t.Form, t.Name, t.From, t.Package = of.Form, of.Name, of.From, of.Package
	}
	t.Inner = l.types(args)
	return t
}

func (l *astLowering) arrayType(t *Type, v *ast.ArrayType) {
	switch v.Len.(type) {
	case nil:
		t.Form = FormList
	case *ast.Ellipsis:
	default:
		t.Inner = []Node{l.expr(v.Len)}
	}
	t.Inner = append(t.Inner, l.typ(v.Elt))
}

func (l *astLowering) types(list []ast.Expr) []Node {
	var out []Node
	for _, e := range list {
		out = append(out, l.typ(e))
	}
	return out
}

func (l *astLowering) union(e ast.Expr) []Node {
	if v, ok := e.(*ast.BinaryExpr); ok && v.Op == token.OR {
		return append(l.union(v.X), l.union(v.Y)...)
	}
	return []Node{l.typ(e)}
}

func (l *astLowering) fields(list *ast.FieldList) []Node {
	var out []Node
	for _, field := range list.List {
		f := &Field{Span: l.span(field), Names: goIdentNames(field.Names), Type: l.typ(field.Type)}
		if t, ok := f.Type.(*Type); ok && f.Embedded() && t.Form == FormPointer {
			t.Span = f.Span // as goLowering has it.
		}
		if field.Tag != nil {
			f.Tag = l.literal(field.Tag, LiteralString)
		}
		out = append(out, f)
	}
	return out
}

// members lowers what an interface lists: methods and other types.
func (l *astLowering) members(list *ast.FieldList) []Node {
	var out []Node
	for _, field := range list.List {
		if sig, ok := field.Type.(*ast.FuncType); ok && len(field.Names) == 1 {
			out = append(out, &Func{Span: l.span(field), Name: field.Names[0].Name, Signature: l.signature(sig)})
			continue
		}
		out = append(out, l.typ(field.Type))
	}
	return out
}

func (l *astLowering) exprs(list []ast.Expr) []Node {
	var out []Node
	for _, e := range list {
		out = append(out, l.expr(e))
	}
	return out
}

func (l *astLowering) expr(e ast.Expr) Node {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return l.expr(v.X)
	case *ast.Ident:
		return l.name(v)
	case *ast.BasicLit:
		return l.basic(v)
	case *ast.SelectorExpr:
		return l.member(v)
	case *ast.CallExpr:
		return l.call(v)
	case *ast.FuncLit:
		return &Lambda{Span: l.span(v), Signature: l.signature(v.Type), Body: l.body(v.Body)}
	case *ast.CompositeLit:
		c := &Collection{Span: l.span(v), Items: l.exprs(v.Elts)}
		if v.Type != nil {
			c.Type = l.typ(v.Type)
		}
		return c
	case *ast.KeyValueExpr:
		return &Pair{Span: l.span(v), Key: l.expr(v.Key), Value: l.expr(v.Value)}
	case *ast.TypeAssertExpr:
		a := &Assertion{Span: l.span(v), Value: l.expr(v.X)}
		if v.Type != nil {
			a.Type = l.typ(v.Type)
		}
		return a
	case *ast.ArrayType, *ast.StructType, *ast.FuncType, *ast.InterfaceType, *ast.MapType, *ast.ChanType:
		return l.typ(v)
	}
	return l.operator(e)
}

func (l *astLowering) operator(e ast.Expr) Node {
	g := &Group{Span: l.span(e)}
	switch v := e.(type) {
	case *ast.StarExpr:
		return &Pointer{Span: g.Span, Of: l.expr(v.X)}
	case *ast.UnaryExpr:
		switch v.Op { //nolint:exhaustive // the other operators are Groups.
		case token.AND:
			return &Pointer{Span: g.Span, Of: l.expr(v.X), Address: true}
		case token.ARROW:
			return &Channel{Span: g.Span, Inner: []Node{l.expr(v.X)}}
		}
		g.Inner = []Node{l.expr(v.X)}
	case *ast.BinaryExpr:
		g.Inner = []Node{l.expr(v.X), l.expr(v.Y)}
	case *ast.IndexExpr:
		g.Inner = []Node{l.expr(v.X), l.expr(v.Index)}
	case *ast.IndexListExpr:
		g.Inner = append([]Node{l.expr(v.X)}, l.types(v.Indices)...)
	case *ast.SliceExpr:
		g.Inner = []Node{l.expr(v.X)}
		for _, at := range []ast.Expr{v.Low, v.High, v.Max} {
			if at != nil {
				g.Inner = append(g.Inner, l.expr(at))
			}
		}
	}
	return g
}

func (l *astLowering) name(id *ast.Ident) Node {
	switch id.Name {
	case goTrue, goFalse:
		return &Literal{Span: l.span(id), Kind: LiteralBool, Value: id.Name}
	case goNil:
		return &Literal{Span: l.span(id), Kind: LiteralNull, Value: id.Name}
	}
	return &Name{Span: l.span(id), Text: id.Name}
}

func (l *astLowering) basic(v *ast.BasicLit) *Literal {
	switch v.Kind { //nolint:exhaustive // the other kinds of literal are numbers.
	case token.STRING:
		return l.literal(v, LiteralString)
	case token.CHAR:
		return l.literal(v, LiteralChar)
	}
	return l.literal(v, LiteralNumber)
}

func (l *astLowering) literal(v *ast.BasicLit, kind LiteralKind) *Literal {
	return newGoLiteral(l.span(v), kind, v.Value)
}

func (l *astLowering) member(v *ast.SelectorExpr) *Member {
	m := &Member{Span: l.span(v), Of: l.expr(v.X), Name: v.Sel.Name}
	if base, ok := m.Of.(*Name); ok {
		base.From = l.imports[base.Text]
	}
	return m
}

func (l *astLowering) call(v *ast.CallExpr) *Call {
	c := &Call{Span: l.span(v), Args: l.exprs(v.Args)}
	if fn, ok := v.Fun.(*ast.Ident); ok && len(v.Args) > 0 && (fn.Name == "make" || fn.Name == "new") {
		if canBeType(v.Args[0]) {
			c.Args[0] = l.typ(v.Args[0])
		}
	}
	callee := v.Fun
	switch fn := callee.(type) {
	case *ast.IndexExpr:
		if canBeType(fn.Index) {
			callee, c.TypeArgs = fn.X, []Node{l.typ(fn.Index)}
		}
	case *ast.IndexListExpr:
		callee, c.TypeArgs = fn.X, l.types(fn.Indices)
	}
	c.Callee = l.expr(callee)
	return c
}

// canBeType tells f[T](x) from table[1](x). Both f[i](x) and f[T](x) count,
// because only the declaration of the name in brackets tells those apart.
func canBeType(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name != goTrue && v.Name != goFalse && v.Name != goNil
	case *ast.ArrayType, *ast.StructType, *ast.FuncType, *ast.InterfaceType, *ast.MapType, *ast.ChanType:
		return true
	case *ast.SelectorExpr:
		_, ok := v.X.(*ast.Ident)
		return ok
	case *ast.ParenExpr:
		return canBeType(v.X)
	case *ast.StarExpr:
		return canBeType(v.X)
	case *ast.IndexExpr:
		return canBeType(v.X) && canBeType(v.Index)
	case *ast.IndexListExpr:
		return canBeType(v.X)
	}
	return false
}
