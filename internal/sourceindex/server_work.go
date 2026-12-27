package sourceindex

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// ServerSigns counts what a Go package's hand-written code does to receive
// requests. Names such as Handler, embedded files and generated stubs are not
// among them: shared code has those too.
type ServerSigns struct {
	// Routes counts calls that bind a route path written in the call.
	Routes int `json:"routes,omitempty"`
	// Services counts gRPC registrations and Connect handlers built.
	Services int `json:"services,omitempty"`
	// Listens counts listeners started.
	Listens int `json:"listens,omitempty"`
	// Handlers counts functions that take a request and its response writer,
	// and none that wrap a handler they are given.
	Handlers int `json:"handlers,omitempty"`
	// Weak counts route calls without a path in sight and types that embed a
	// generated service's default implementation.
	Weak int `json:"weak,omitempty"`
	// HandlerLines and FuncLines size the handlers against all functions.
	HandlerLines int `json:"handlerLines,omitempty"`
	FuncLines    int `json:"funcLines,omitempty"`
}

// serverCall says what to do with a Go package whose evidence looks like a
// server.
type serverCall int

const (
	serverNo    serverCall = iota // shared code: nothing in it receives requests
	serverDoubt                   // a trace of serving, too weak to decide
	serverYes                     // it receives requests
)

// judgeServer decides whether a Go package that looks like a server is one. A
// nil receiver means the package's bodies were not read, so its label stands.
//
// The rule was fixed on some of 32 open-source Go projects and tried on the
// rest: of 22 packages it called shared, reviewers read 20 as shared and 2 as servers.
func (s *ServerSigns) judgeServer() serverCall {
	switch {
	case s == nil, s.Routes > 0, s.Services > 0, s.Listens > 0,
		s.FuncLines > 0 && s.HandlerLines*2 >= s.FuncLines:
		return serverYes
	case s.Handlers > 0, s.Weak > 0:
		return serverDoubt
	default:
		return serverNo
	}
}

// evidence lists the traces behind a doubt.
func (s *ServerSigns) evidence() []string {
	var out []string
	if s.Handlers > 0 {
		out = append(out, "handles_requests:"+strconv.Itoa(s.Handlers))
	}
	if s.Weak > 0 {
		out = append(out, "weak_serving_calls:"+strconv.Itoa(s.Weak))
	}
	return out
}

// gateGoServer takes the server label off a Go package that only looks like a
// server, and publishes a doubtful one as unknown. It returns the evidence the
// later passes should read.
func gateGoServer(ev PackageEvidence, node RoleNode, internalOut int) (PackageEvidence, RoleNode) {
	if node.Role != RoleHTTPSurface || node.Language != LangGo {
		return ev, node
	}
	switch ev.ServerSigns.judgeServer() {
	case serverNo:
		ev = withoutServerEvidence(ev)
		return ev, classifyPackage(ev, internalOut)
	case serverYes:
		return ev, node
	case serverDoubt:
		ev = withoutServerEvidence(ev)
		return ev, RoleNode{
			Path: node.Path, Role: RoleUnknown, Confidence: confidenceConflict,
			Evidence: append(node.Evidence, ev.ServerSigns.evidence()...), InspectedStage: 1,
			CandidateRole: RoleHTTPSurface, Modifiers: collectModifiers(ev, RoleUnknown), Language: node.Language,
		}
	}
	return ev, node
}

func withoutServerEvidence(ev PackageEvidence) PackageEvidence {
	ev.EmbedsStatic, ev.HTTPSurfaceIdent, ev.GRPCServerIdent = false, false, false
	ev.HTTPMuxParam, ev.HTTPRouteRegister, ev.HTTPListenServe, ev.HTTPFileServer = false, false, false, false
	ev.HTTPHandlerSignature, ev.HTTPFrameworkRoute, ev.HTTPHandlerResult = false, false, false
	if ev.DeliveryHint == DeliveryServerHTTP || ev.DeliveryHint == DeliveryServerGRPC {
		ev.DeliveryHint = ""
	}
	return ev
}

// add reads one file's functions. Generated files are skipped: a stub offers
// to register a service, and only its caller does so.
func (s *ServerSigns) add(fset *token.FileSet, file *ast.File) {
	if ast.IsGenerated(file) {
		return
	}
	imports := fileImports(file)
	ast.Inspect(file, func(n ast.Node) bool {
		if st, ok := n.(*ast.StructType); ok {
			s.addEmbeddedServices(st, imports)
		}
		return true
	})
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			s.addFunc(fset, fn, imports)
		}
	}
}

func (s *ServerSigns) addEmbeddedServices(st *ast.StructType, imports map[string]string) {
	for _, f := range st.Fields.List {
		if len(f.Names) > 0 {
			continue
		}
		_, name := importedName(unstar(f.Type), imports)
		if strings.HasPrefix(name, "Unimplemented") || strings.HasPrefix(name, "Unsafe") && strings.HasSuffix(name, "Server") {
			s.Weak++
		}
	}
}

func (s *ServerSigns) addFunc(fset *token.FileSet, fn *ast.FuncDecl, imports map[string]string) {
	lines := func(n ast.Node) int { return fset.Position(n.End()).Line - fset.Position(n.Pos()).Line + 1 }
	s.FuncLines += lines(fn)
	handles, wraps := requestParams(fn.Type, imports)
	if handles && !wraps {
		s.Handlers++
		s.HandlerLines += lines(fn)
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			// A literal inside a wrapper is the wrapper's own body, and one
			// inside a handler is counted with it.
			if litHandles, litWraps := requestParams(v.Type, imports); litHandles && !litWraps && !wraps && !handles {
				s.Handlers++
				s.HandlerLines += lines(v)
			}
		case *ast.CallExpr:
			s.addCall(v)
		}
		return true
	})
}

func (s *ServerSigns) addCall(call *ast.CallExpr) {
	name, method := "", false
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		name, method = fn.Sel.Name, true
	case *ast.Ident:
		name = fn.Name
	}
	switch {
	case strings.HasPrefix(name, "Register") && len(call.Args) > 1 &&
		(strings.HasSuffix(name, "Server") || strings.HasSuffix(name, "HandlerFromEndpoint")),
		strings.HasPrefix(name, "New") && strings.HasSuffix(name, "ServiceHandler"):
		s.Services++
	case name == "ListenAndServe", name == "ListenAndServeTLS", name == "Serve" && len(call.Args) > 0:
		s.Listens++
	}
	if _, ok := goRouteCalls[name]; !ok || len(call.Args) < 2 {
		return
	}
	for _, arg := range call.Args[:2] {
		if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING &&
			(strings.Contains(lit.Value, "/") || lit.Value == `""`) {
			s.Routes++
			return
		}
	}
	if method && (strings.HasPrefix(name, "Handle") || name == strings.ToUpper(name)) {
		s.Weak++
	}
}

// Names the readers of Go function bodies look for.
const (
	goHTTPImport      = "net/http"
	goClientType      = "Client"
	goContextType     = "Context"
	goFiberCtxType    = "Ctx"
	goHandlerFuncType = "HandlerFunc"
)

// goRouteCalls are the router methods of net/http and the common frameworks.
//
//nolint:goconst // the table reads best as the method names it lists.
var goRouteCalls = map[string]struct{}{
	"Handle": {}, "HandleFunc": {}, "Method": {}, "Route": {}, "Mount": {}, "Group": {}, "PathPrefix": {}, "Any": {},
	"GET": {}, "POST": {}, "PUT": {}, "DELETE": {}, "PATCH": {}, "HEAD": {}, "OPTIONS": {},
	"Get": {}, "Post": {}, "Put": {}, "Delete": {}, "Patch": {},
}

// requestParams reports whether a function takes a request with its response
// writer, or a framework's context for both, and whether it takes a handler to
// wrap.
func requestParams(typ *ast.FuncType, imports map[string]string) (handles, wraps bool) {
	if typ.Params == nil {
		return false, false
	}
	var writer, request bool
	for _, p := range typ.Params.List {
		from, name := importedName(unstar(p.Type), imports)
		switch {
		case from == goHTTPImport:
			writer = writer || name == "ResponseWriter"
			request = request || name == "Request"
			wraps = wraps || name == "Handler" || name == goHandlerFuncType
		case strings.Contains(from, "gin-gonic/gin"), strings.Contains(from, "labstack/echo"):
			writer = writer || name == goContextType
			request = request || name == goContextType
			wraps = wraps || name == goHandlerFuncType
		case strings.Contains(from, "gofiber/fiber"):
			writer = writer || name == goFiberCtxType
			request = request || name == goFiberCtxType
		}
	}
	return writer && request, wraps
}

func unstar(expr ast.Expr) ast.Expr {
	if star, ok := expr.(*ast.StarExpr); ok {
		return star.X
	}
	return expr
}
