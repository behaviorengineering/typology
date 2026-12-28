package sourceindex

import (
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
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
	expr    meaning.Node
	imports map[string]string
}

func newTelemetryShapes() *telemetryShapes {
	return &telemetryShapes{pkgValues: map[string]fileExpr{}, passThrough: true}
}

func (s *telemetryShapes) add(f *meaning.File) {
	imports := map[string]string{}
	for _, imp := range f.Imports {
		if name := treeImportName(imp); name != "_" && name != "." {
			imports[name] = imp.Path
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.ValueDef:
			if d.Constant || len(d.Values) != len(d.Names) {
				break
			}
			for i, name := range d.Names {
				s.pkgValues[name] = fileExpr{d.Values[i], imports}
			}
		case *meaning.Func:
			s.noteServeHTTP(d)
		}
		meaning.Walk(decl, func(n meaning.Node) bool {
			if call, ok := n.(*meaning.Call); ok && len(call.TypeArgs) == 0 {
				s.noteCall(call, imports)
			}
			return true
		})
	}
}

func (s *telemetryShapes) noteCall(call *meaning.Call, imports map[string]string) {
	m, ok := call.Callee.(*meaning.Member)
	if !ok {
		return
	}
	if _, ok := routeMethods[m.Name]; ok && len(call.Args) >= 2 {
		s.handlers = append(s.handlers, fileExpr{call.Args[1], imports})
	}
	if _, ok := otelWrapConstructors[m.Name]; ok && importedPackage(m.Of, imports) == otelHTTPImport {
		s.wrapsOTel = true
	}
}

// noteServeHTTP clears passThrough when a ServeHTTP method does not hand the
// request to a handler held in one of the receiver's fields.
func (s *telemetryShapes) noteServeHTTP(fn *meaning.Func) {
	if fn.Receiver == nil || fn.Name != methodServeHTTP || fn.Body == nil {
		return
	}
	delegates := false
	if names := fn.Receiver.Names; len(names) > 0 {
		meaning.Walk(fn.Body, func(n meaning.Node) bool {
			delegates = delegates || servesField(n, names[0])
			return !delegates
		})
	}
	if !delegates {
		s.passThrough = false
	}
}

// servesField reports a call such as recv.next.ServeHTTP(w, r).
func servesField(n meaning.Node, recv string) bool {
	call, ok := n.(*meaning.Call)
	if !ok || len(call.TypeArgs) > 0 {
		return false
	}
	m, ok := call.Callee.(*meaning.Member)
	if !ok || m.Name != methodServeHTTP {
		return false
	}
	field, ok := m.Of.(*meaning.Member)
	if !ok {
		return false
	}
	base, ok := field.Of.(*meaning.Name)
	return ok && base.Text == recv
}

// result reports whether the package serves only telemetry handlers, and
// whether it only wraps traffic with telemetry.
func (s *telemetryShapes) result() (servesOnly, wrapsOnly bool) {
	allTelemetry := true
	for _, h := range s.handlers {
		allTelemetry = allTelemetry && s.isTelemetryHandler(h, 0)
	}
	return allTelemetry && len(s.handlers) > 0, allTelemetry && s.wrapsOTel && s.passThrough
}

// isTelemetryHandler reports whether a handler expression comes from a
// telemetry library, directly, through a wrapper, or through variables.
func (s *telemetryShapes) isTelemetryHandler(h fileExpr, hops int) bool {
	if hops > maxHandlerHops {
		return false
	}
	switch e := h.expr.(type) {
	case *meaning.Member:
		return isTelemetryImport(importedPackage(e.Of, h.imports)) ||
			e.Name == methodServeHTTP && s.isTelemetryHandler(fileExpr{e.Of, h.imports}, hops)
	case *meaning.Call:
		m, ok := e.Callee.(*meaning.Member)
		if !ok || len(e.TypeArgs) > 0 {
			return false
		}
		if isTelemetryImport(importedPackage(m.Of, h.imports)) {
			return true
		}
		_, wraps := handlerWrappers[m.Name]
		return wraps && len(e.Args) == 1 && s.isTelemetryHandler(fileExpr{e.Args[0], h.imports}, hops)
	case *meaning.Name:
		values := s.nameValues(e, h.imports, hops)
		for _, v := range values {
			if !s.isTelemetryHandler(v, hops+1) {
				return false
			}
		}
		return len(values) > 0
	}
	return false
}

// nameValues returns the expressions a variable can hold: its assigned or
// declared value, or each element of the collection a range loop takes it
// from, or nil when they are not known.
func (s *telemetryShapes) nameValues(name *meaning.Name, imports map[string]string, hops int) []fileExpr {
	switch d := name.Decl.(type) {
	case nil:
		if v, ok := s.pkgValues[name.Text]; ok {
			return []fileExpr{v}
		}
	case *meaning.Assign:
		for i, target := range d.Targets {
			if t, ok := target.(*meaning.Name); !ok || t.Text != name.Text || t.Decl != name.Decl {
				continue
			}
			switch {
			case d.Each && i > 0:
				return s.collectionValues(fileExpr{d.Values[0], imports}, hops)
			case !d.Each && len(d.Values) == len(d.Targets):
				return []fileExpr{{d.Values[i], imports}}
			}
			return nil
		}
	case *meaning.ValueDef:
		for i, declared := range d.Names {
			if declared == name.Text && i < len(d.Values) {
				return []fileExpr{{d.Values[i], imports}}
			}
		}
	}
	return nil
}

// collectionValues returns the element values of a map or slice literal,
// following a variable that holds one.
func (s *telemetryShapes) collectionValues(ref fileExpr, hops int) []fileExpr {
	if hops > maxHandlerHops {
		return nil
	}
	switch v := ref.expr.(type) {
	case *meaning.Name:
		if values := s.nameValues(v, ref.imports, hops+1); len(values) == 1 {
			return s.collectionValues(values[0], hops+1)
		}
	case *meaning.Collection:
		out := make([]fileExpr, 0, len(v.Items))
		for _, item := range v.Items {
			if pair, ok := item.(*meaning.Pair); ok {
				item = pair.Value
			}
			out = append(out, fileExpr{item, ref.imports})
		}
		return out
	}
	return nil
}

// importedPackage returns the import path a name stands for, or "" when a
// local or package variable shadows it.
func importedPackage(n meaning.Node, imports map[string]string) string {
	if name, ok := n.(*meaning.Name); ok && name.Decl == nil {
		return imports[name.Text]
	}
	return ""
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
