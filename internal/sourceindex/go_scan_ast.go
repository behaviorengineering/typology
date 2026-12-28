package sourceindex

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"unicode"
	"unicode/utf8"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// astGoReader reads Go files with Go's own parser.
type astGoReader struct {
	fset       *token.FileSet
	containers containerShapes
	telemetry  *telemetryShapes
	uses       *importUseShapes
	accessors  *accessorShapes
}

func newASTGoReader() goFileReader {
	return &astGoReader{
		fset: token.NewFileSet(), containers: newContainerShapes(), telemetry: newTelemetryShapes(),
		uses: newImportUseShapes(), accessors: newAccessorShapes(),
	}
}

func (r *astGoReader) read(file string, src []byte, scan *goScan) error {
	parsed, err := parser.ParseFile(r.fset, file, src, parser.ParseComments)
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.scanPackage", "parse file").
			With("file", file)
	}
	r.containers.add(parsed)
	r.telemetry.add(parsed)
	r.uses.add(parsed)
	r.accessors.add(parsed)
	scan.contract.add(generatorName(parsed))
	scan.work.add(parsed)
	scan.ev.ServerSigns.add(r.fset, parsed)
	scan.ev.AdapterSigns.add(r.fset, parsed)
	scan.ev.CommandSigns.add(r.fset, parsed)
	scan.packageDoc(parsed.Doc.Text())
	names := newGoFileNames()
	for _, imp := range parsed.Imports {
		scan.addImport(strings.Trim(imp.Path.Value, `"`), importAlias(imp), &names)
	}
	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			body, sig := nodeSource(r.fset, src, d), astSignature(d.Type)
			if d.Recv != nil {
				scan.addMethod(receiverTypeName(d.Recv), d.Name.Name, body, sig, names)
			} else {
				scan.addFunc(d.Name.Name, body, sig, names)
			}
			if d.Body != nil {
				astCalls(d.Body, names, scan)
			}
		case *ast.GenDecl:
			r.genDecl(d, src, scan)
		}
	}
	return nil
}

func (r *astGoReader) finish(ev *PackageEvidence) {
	ev.HoldsDIContainer, ev.serviceBagImports = r.containers.result()
	ev.TelemetryServesOnly, ev.TelemetryWrapsOnly = r.telemetry.result()
	ev.importUses = r.uses
	ev.GlobalAccessors = r.accessors.result()
}

func (r *astGoReader) genDecl(d *ast.GenDecl, src []byte, scan *goScan) {
	scan.addEmbeds(commentTexts(d.Doc))
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			_, isInterface := s.Type.(*ast.InterfaceType)
			scan.addType(goTypeDef{
				name: s.Name.Name, body: typeSpecSource(r.fset, src, d, s), isError: isErrorType(s.Type),
				isInterface: isInterface, jsonTags: structHasJSONTag(s.Type),
			})
		case *ast.ValueSpec:
			scan.addEmbeds(commentTexts(s.Doc))
			for _, name := range s.Names {
				scan.addValue(name.Name)
			}
		}
	}
}

// astCalls hands over the calls of a function body, and its literal switch cases.
func astCalls(body *ast.BlockStmt, names goFileNames, scan *goScan) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			scan.addCall(goCallShape{name: fun.Name}, names)
		case *ast.SelectorExpr:
			shape := goCallShape{name: fun.Sel.Name, member: true}
			if id, ok := fun.X.(*ast.Ident); ok {
				shape.base = id.Name
			}
			scan.addCall(shape, names)
		}
		return true
	})
	if countStringSwitchCases(body) >= minSubcommandCases {
		scan.ev.CLISubcommand = true
	}
}

func astSignature(typ *ast.FuncType) goSignature {
	shapes := func(list *ast.FieldList) []goTypeShape {
		if list == nil {
			return nil
		}
		out := make([]goTypeShape, 0, len(list.List))
		for _, field := range list.List {
			out = append(out, astTypeShape(field.Type))
		}
		return out
	}
	return goSignature{params: shapes(typ.Params), results: shapes(typ.Results)}
}

func astTypeShape(expr ast.Expr) goTypeShape {
	var shape goTypeShape
	target := unwrapExpr(expr)
	shape.pointer = target != expr
	switch t := target.(type) {
	case *ast.Ident:
		shape.name = t.Name
	case *ast.SelectorExpr:
		shape.name = t.Sel.Name
		if id, ok := t.X.(*ast.Ident); ok {
			shape.pkg = id.Name
		}
	case *ast.ArrayType:
		elem, ok := t.Elt.(*ast.Ident)
		shape.strings = t.Len == nil && ok && elem.Name == goStringType
	case *ast.MapType:
		if key, ok := t.Key.(*ast.Ident); ok && key.Name == goStringType {
			shape.mapTo = astTypeShape(t.Value).name
		}
	}
	return shape
}

func commentTexts(doc *ast.CommentGroup) []string {
	if doc == nil {
		return nil
	}
	out := make([]string, 0, len(doc.List))
	for _, c := range doc.List {
		out = append(out, c.Text)
	}
	return out
}

// goStringType is Go's built-in string type.
const goStringType = "string"

// minSubcommandCases is how many literal switch cases in one function read as
// a dispatch on subcommands.
const minSubcommandCases = 3

func isExportedGoName(name string) bool {
	first, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(first)
}
