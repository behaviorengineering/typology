package sourceindex

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// otelHTTPImport is OpenTelemetry's net/http instrumentation, whose handler
// and transport constructors wrap traffic without serving any of their own.
const otelHTTPImport = "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

// methodServeHTTP is the http.Handler method.
const methodServeHTTP = "ServeHTTP"

// maxHandlerHops bounds how far a handler value is followed back through
// variables, so a cycle of assignments cannot loop.
const maxHandlerHops = 4

// telemetryHandlerImports are libraries whose handlers serve only telemetry
// or profiling data.
var telemetryHandlerImports = map[string]struct{}{
	"github.com/prometheus/client_golang/prometheus/promhttp": {},
	"github.com/labstack/echo-contrib/echoprometheus":         {},
	"net/http/pprof": {},
	"expvar":         {},
}

// handlerWrappers turn one handler into another without serving anything of
// their own, so the handler they wrap decides what is served.
var handlerWrappers = map[string]struct{}{"WrapHandler": {}, "WrapHandlerFunc": {}, "HandlerFunc": {}}

// otelWrapConstructors are the otelhttp constructors that wrap a handler or a
// transport with telemetry.
var otelWrapConstructors = map[string]struct{}{"NewHandler": {}, "NewTransport": {}}

// routeMethods register a handler on a mux or router; the handler is the
// second argument. The list is broad on purpose: a call it wrongly counts can
// only keep a package a server.
var routeMethods = nameSet("Handle HandleFunc Mount GET POST PUT PATCH DELETE HEAD OPTIONS Any " +
	"Get Post Put Patch Delete Head Options")

// telemetryShapes collects, across a package's files, the evidence that its
// HTTP is only telemetry plumbing.
type telemetryShapes struct {
	pkgValues   map[string]fileExpr
	handlers    []fileExpr
	wrapsOTel   bool
	passThrough bool
}

// fileExpr is an expression with the import names of the file it is in, so
// a value followed into another file is read against that file's imports.
type fileExpr struct {
	expr    ast.Expr
	imports map[string]string
}

func newTelemetryShapes() *telemetryShapes {
	return &telemetryShapes{pkgValues: map[string]fileExpr{}, passThrough: true}
}

// add records one parsed production file.
func (s *telemetryShapes) add(f *ast.File) {
	imports := map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if name := importName(imp); name != "_" && name != "." {
			imports[name] = path
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			s.notePackageValues(d, imports)
		case *ast.FuncDecl:
			s.noteServeHTTP(d)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if _, ok := routeMethods[sel.Sel.Name]; ok && len(call.Args) >= 2 {
			s.handlers = append(s.handlers, fileExpr{expr: call.Args[1], imports: imports})
		}
		if _, ok := otelWrapConstructors[sel.Sel.Name]; ok && importedPackage(sel.X, imports) == otelHTTPImport {
			s.wrapsOTel = true
		}
		return true
	})
}

// notePackageValues records package-level variables with their initial
// values, so a handler taken from one can be followed across files.
func (s *telemetryShapes) notePackageValues(d *ast.GenDecl, imports map[string]string) {
	if d.Tok != token.VAR {
		return
	}
	for _, spec := range d.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || len(vs.Values) != len(vs.Names) {
			continue
		}
		for i, name := range vs.Names {
			s.pkgValues[name.Name] = fileExpr{expr: vs.Values[i], imports: imports}
		}
	}
}

// noteServeHTTP clears passThrough when a ServeHTTP method does not hand the
// request to a handler held in one of the receiver's fields.
func (s *telemetryShapes) noteServeHTTP(fn *ast.FuncDecl) {
	if fn.Recv == nil || fn.Name.Name != methodServeHTTP || fn.Body == nil {
		return
	}
	if len(fn.Recv.List) == 0 || len(fn.Recv.List[0].Names) == 0 {
		s.passThrough = false
		return
	}
	recv := fn.Recv.List[0].Names[0].Name
	delegates := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || delegates {
			return !delegates
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != methodServeHTTP {
			return true
		}
		field, ok := sel.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := field.X.(*ast.Ident); ok && id.Name == recv {
			delegates = true
		}
		return true
	})
	if !delegates {
		s.passThrough = false
	}
}

// result reports whether the package serves only telemetry handlers, and
// whether it only wraps traffic with telemetry.
func (s *telemetryShapes) result() (servesOnly, wrapsOnly bool) {
	allTelemetry := true
	for _, h := range s.handlers {
		if !s.isTelemetryHandler(h, 0) {
			allTelemetry = false
			break
		}
	}
	servesOnly = allTelemetry && len(s.handlers) > 0
	wrapsOnly = allTelemetry && s.wrapsOTel && s.passThrough
	return servesOnly, wrapsOnly
}

// isTelemetryHandler reports whether a handler expression comes from a
// telemetry library, directly, through a wrapper, or through variables.
func (s *telemetryShapes) isTelemetryHandler(h fileExpr, hops int) bool {
	if hops > maxHandlerHops {
		return false
	}
	imports := h.imports
	switch e := h.expr.(type) {
	case *ast.ParenExpr:
		return s.isTelemetryHandler(fileExpr{e.X, imports}, hops)
	case *ast.SelectorExpr:
		if isTelemetryImport(importedPackage(e.X, imports)) {
			return true
		}
		if e.Sel.Name == methodServeHTTP {
			return s.isTelemetryHandler(fileExpr{e.X, imports}, hops)
		}
		return false
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if isTelemetryImport(importedPackage(sel.X, imports)) {
			return true
		}
		if _, ok := handlerWrappers[sel.Sel.Name]; ok && len(e.Args) == 1 {
			return s.isTelemetryHandler(fileExpr{e.Args[0], imports}, hops)
		}
		return false
	case *ast.Ident:
		values, ok := s.identValues(fileExpr{e, imports}, hops)
		if !ok || len(values) == 0 {
			return false
		}
		for _, v := range values {
			if !s.isTelemetryHandler(v, hops+1) {
				return false
			}
		}
		return true
	}
	return false
}

// identValues returns the expressions a variable can hold: its assigned or
// declared value, or each element of the collection a range loop takes it
// from.
func (s *telemetryShapes) identValues(ref fileExpr, hops int) ([]fileExpr, bool) {
	id, ok := ref.expr.(*ast.Ident)
	if !ok {
		return nil, false
	}
	if id.Obj == nil {
		v, ok := s.pkgValues[id.Name]
		return []fileExpr{v}, ok
	}
	switch d := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		i := identIndex(d.Lhs, id)
		if i < 0 {
			return nil, false
		}
		if len(d.Rhs) == 1 {
			if r, ok := d.Rhs[0].(*ast.UnaryExpr); ok && r.Op == token.RANGE {
				if i == 0 {
					return nil, false
				}
				return s.collectionValues(fileExpr{r.X, ref.imports}, hops)
			}
		}
		if len(d.Rhs) != len(d.Lhs) {
			return nil, false
		}
		return []fileExpr{{d.Rhs[i], ref.imports}}, true
	case *ast.ValueSpec:
		for i, name := range d.Names {
			if name.Obj == id.Obj && i < len(d.Values) {
				return []fileExpr{{d.Values[i], ref.imports}}, true
			}
		}
	}
	return nil, false
}

// collectionValues returns the element values of a map or slice literal,
// following a variable that holds one.
func (s *telemetryShapes) collectionValues(ref fileExpr, hops int) ([]fileExpr, bool) {
	if hops > maxHandlerHops {
		return nil, false
	}
	if _, ok := ref.expr.(*ast.Ident); ok {
		values, ok := s.identValues(ref, hops+1)
		if !ok || len(values) != 1 {
			return nil, false
		}
		return s.collectionValues(values[0], hops+1)
	}
	lit, ok := ref.expr.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	out := make([]fileExpr, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			out = append(out, fileExpr{kv.Value, ref.imports})
			continue
		}
		out = append(out, fileExpr{elt, ref.imports})
	}
	return out, true
}

// identIndex returns the position in exprs of the identifier declaring the
// same variable as target, or -1.
func identIndex(exprs []ast.Expr, target *ast.Ident) int {
	for i, e := range exprs {
		if id, ok := e.(*ast.Ident); ok && id.Obj == target.Obj {
			return i
		}
	}
	return -1
}

// importedPackage returns the import path an identifier names, or "" when it
// is not an import (a local or package variable shadows it).
func importedPackage(expr ast.Expr, imports map[string]string) string {
	id, ok := expr.(*ast.Ident)
	if !ok || id.Obj != nil {
		return ""
	}
	return imports[id.Name]
}

// nameSet builds a set from space-separated names.
func nameSet(names string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, n := range strings.Fields(names) {
		out[n] = struct{}{}
	}
	return out
}

func isTelemetryImport(path string) bool {
	_, ok := telemetryHandlerImports[path]
	return ok
}
