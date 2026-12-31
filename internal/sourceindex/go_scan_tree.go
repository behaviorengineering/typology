package sourceindex

import (
	"go/ast"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// treeGoReader reads the syntax of one Go package's files through the shared
// tree. It hands plain facts to a goScan, which holds the rules.
type treeGoReader struct {
	reader     *meaning.GoReader
	containers containerShapes
	telemetry  *telemetryShapes
	uses       *importUseShapes
	accessors  *accessorShapes
	server     *serverShapes
	config     *configShapes
}

func newTreeGoReader(reader *meaning.GoReader) *treeGoReader {
	return &treeGoReader{
		reader: reader, containers: newContainerShapes(), telemetry: newTelemetryShapes(),
		uses: newImportUseShapes(), accessors: newAccessorShapes(), server: newServerShapes(), config: newConfigShapes(),
	}
}

// read adds one production file.
func (r *treeGoReader) read(file string, src []byte, scan *goScan) error {
	f, err := r.reader.Read(src)
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.scanPackage", "parse file").
			With("file", file)
	}
	r.containers.add(f)
	r.telemetry.add(f)
	r.uses.trees = append(r.uses.trees, f)
	r.accessors.add(f)
	scan.contract.add(treeGeneratorName(f))
	treeWork(scan.work, f)
	r.server.add(f)
	r.config.add(f)
	treeAdapter(scan.ev.AdapterSigns, f)
	treeCommand(scan.ev.CommandSigns, f)
	scan.packageDoc(treeDocText(f.Doc(f.Clause)))
	names := newGoFileNames()
	for _, imp := range f.Imports {
		scan.addImport(imp.Path, treeImportAlias(imp), &names)
	}
	text := func(s meaning.Span) string { return string(src[s.Start:s.End]) }
	sharing := map[meaning.Span]int{} // statement -> definitions in it
	for _, decl := range f.Decls {
		if d, ok := decl.(*meaning.TypeDef); ok {
			sharing[d.Statement]++
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.Func:
			sig := treeSignature(d.Signature)
			if d.Receiver != nil {
				scan.addMethod(treeReceiverName(d.Receiver), d.Name, text(d.Span), sig, names)
			} else {
				scan.addFunc(d.Name, text(d.Span), sig, names)
			}
			if d.Body != nil {
				treeCalls(d.Body, names, scan)
			}
		case *meaning.TypeDef:
			scan.addEmbeds(treeComments(f.Doc(d.Statement)))
			body := d.Span
			if sharing[d.Statement] == 1 {
				body = d.Statement
			}
			typ, _ := d.Type.(*meaning.Type)
			scan.addType(goTypeDef{
				name: d.Name, body: text(body), isError: treeIsErrorType(d.Type),
				isInterface: typ != nil && typ.Form == meaning.FormInterface, jsonTags: treeHasJSONTag(typ, text),
			})
		case *meaning.ValueDef:
			scan.addEmbeds(treeComments(f.Doc(d.Statement)))
			scan.addEmbeds(treeComments(f.Doc(d.Span)))
			for _, name := range d.Names {
				scan.addValue(name)
			}
		}
	}
	return nil
}

// finish adds the evidence that needs every file of the package.
func (r *treeGoReader) finish(ev *PackageEvidence) {
	ev.HoldsDIContainer, ev.serviceBagImports = r.containers.result()
	ev.TelemetryServesOnly, ev.TelemetryWrapsOnly = r.telemetry.result()
	if ev.ImportsOTel || ev.ImportsPrometheus {
		ev.TelemetrySigns = telemetrySignsOf(r.uses.trees)
	}
	ev.importUses = r.uses
	ev.GlobalAccessors = r.accessors.result()
	if ev.HoldsDIContainer {
		ev.ContainerSigns = containerSignsOf(r.uses.trees, ev.GlobalAccessors)
	}
	ev.ServerSigns = r.server.result()
	ev.ConfigSigns = r.config.result()
}

// treeCalls hands over the calls of a function body, and its literal switch cases.
func treeCalls(body *meaning.Group, names goFileNames, scan *goScan) {
	cases := 0
	meaning.Walk(body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Call:
			if name, member := treeCalleeName(v); name != "" {
				shape := goCallShape{name: name, member: member}
				if m, ok := v.Callee.(*meaning.Member); ok {
					if base, ok := m.Of.(*meaning.Name); ok {
						shape.base = base.Text
					}
				}
				scan.addCall(shape, names)
			}
		case *meaning.Switch:
			for _, c := range v.Cases {
				cases += treeLiterals(c.Values)
			}
		}
		return true
	})
	if cases >= minSubcommandCases {
		scan.ev.CLISubcommand = true
	}
}

// treeLiterals counts the written values, without the named ones true, false and nil.
func treeLiterals(values []meaning.Node) int {
	count := 0
	for _, v := range values {
		if lit, ok := v.(*meaning.Literal); ok && lit.Kind != meaning.LiteralBool && lit.Kind != meaning.LiteralNull {
			count++
		}
	}
	return count
}

// treeCalleeName names the called function, or returns "" for a call with type
// arguments: the rules do not name generic calls.
func treeCalleeName(call *meaning.Call) (name string, member bool) {
	if len(call.TypeArgs) > 0 {
		return "", false
	}
	return call.CalleeName()
}

func treeSignature(sig meaning.Signature) goSignature {
	shapes := func(params []*meaning.Param) []goTypeShape {
		out := make([]goTypeShape, 0, len(params))
		for _, p := range params {
			var shape goTypeShape
			if !p.Rest {
				shape = treeTypeShape(p.Type)
			}
			out = append(out, shape)
		}
		return out
	}
	return goSignature{params: shapes(sig.Params), results: shapes(sig.Results)}
}

func treeTypeShape(n meaning.Node) goTypeShape {
	var shape goTypeShape
	t, ok := n.(*meaning.Type)
	if !ok {
		return shape
	}
	for target := t.Deref(); target != t; target = t.Deref() {
		t, shape.pointer = target, true
	}
	switch {
	case treePlainType(t):
		shape.name = t.Name
		if t.Package != nil {
			shape.pkg = t.Package.Text
		}
	case t.Form == meaning.FormList:
		shape.strings = len(t.Inner) == 1 && treeIsBuiltIn(t.Inner[0], goStringType)
	case t.Form == meaning.FormMap && len(t.Inner) == 2 && treeIsBuiltIn(t.Inner[0], goStringType):
		shape.mapTo = treeTypeShape(t.Inner[1]).name
	}
	return shape
}

// treePlainType reports a type that is only a name, without type arguments.
func treePlainType(t *meaning.Type) bool { return t.Form == meaning.FormNamed && len(t.Inner) == 0 }

// treeIsBuiltIn reports a type written as name alone.
func treeIsBuiltIn(n meaning.Node, name string) bool {
	t, ok := n.(*meaning.Type)
	return ok && treePlainType(t) && t.Package == nil && t.Name == name
}

func treeIsErrorType(n meaning.Node) bool { return treeIsBuiltIn(n, errorTypeName) }

func treeReceiverName(recv *meaning.Param) string {
	if t, ok := recv.Type.(*meaning.Type); ok && treePlainType(t.Deref()) && t.Deref().Package == nil {
		return t.Deref().Name
	}
	return ""
}

func treeHasJSONTag(t *meaning.Type, text func(meaning.Span) string) bool {
	if t == nil || t.Form != meaning.FormRecord {
		return false
	}
	for _, part := range t.Inner {
		if f, ok := part.(*meaning.Field); ok && f.Tag != nil && strings.Contains(text(f.Tag.Span), `json:"`) {
			return true
		}
	}
	return false
}

func treeComments(c *meaning.Comment) []string {
	if c == nil {
		return nil
	}
	return c.Texts
}

// treeDocText is a comment's prose. Go's own rules say which markers and
// directives to leave out.
func treeDocText(c *meaning.Comment) string {
	group := &ast.CommentGroup{}
	for _, text := range treeComments(c) {
		group.List = append(group.List, &ast.Comment{Text: text})
	}
	return group.Text()
}

// treeGeneratorName returns the generator named in a file's generated header, or
// "" when the file is hand-written.
func treeGeneratorName(f *meaning.File) string {
	if !f.Generated {
		return ""
	}
	var header []string
	for _, c := range f.Comments {
		if c.Start > f.Clause.Start {
			break
		}
		header = append(header, c.Texts...)
	}
	return generatorIn(header)
}

// treeImportAlias is the import's alias, or else the last path element.
func treeImportAlias(imp *meaning.Import) string {
	if imp.Alias && imp.Name != "_" && imp.Name != "." {
		return imp.Name
	}
	return imp.Path[strings.LastIndex(imp.Path, "/")+1:]
}

// treeImportName is the name a file uses for an import: its alias, or else the
// last path element, skipping a major version suffix such as /v2.
func treeImportName(imp *meaning.Import) string {
	if imp.Alias {
		return treeImportAlias(imp)
	}
	return lastImportElement(imp.Path)
}

// treeSelector splits what is written as base.name, in an expression or a type.
func treeSelector(n meaning.Node) (base meaning.Node, name string, ok bool) {
	switch v := n.(type) {
	case *meaning.Member:
		return v.Of, v.Name, true
	case *meaning.Type:
		if v.Package != nil {
			return v.Package, v.Name, true
		}
	}
	return nil, "", false
}

// treeImported splits pkg.Name into its import path and name, or returns empty
// strings when n is not a name from an imported package.
func treeImported(n meaning.Node) (from, name string) {
	if base, name, ok := treeSelector(n); ok {
		if pkg, ok := base.(*meaning.Name); ok && pkg.From != "" {
			return pkg.From, name
		}
	}
	return "", ""
}

// treePlainImported is treeImported for a parameter's or a field's type, which
// counts only without type arguments.
func treePlainImported(n meaning.Node) (from, name string) {
	if t, ok := n.(*meaning.Type); ok && treePlainType(t) {
		return treeImported(t)
	}
	return "", ""
}

func treeDeref(n meaning.Node) meaning.Node {
	if t, ok := n.(*meaning.Type); ok {
		return t.Deref()
	}
	return n
}
