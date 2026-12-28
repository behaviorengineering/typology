package sourceindex

import (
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

// addEmbedded counts an embedded type of an imported package.
func (s *ServerSigns) addEmbedded(name string) {
	if strings.HasPrefix(name, "Unimplemented") || strings.HasPrefix(name, "Unsafe") && strings.HasSuffix(name, "Server") {
		s.Weak++
	}
}

// addNamedCall counts a call by its name. A routed call has a route path among
// its first two arguments, or is made on a router.
func (s *ServerSigns) addNamedCall(name string, method bool, args int, routed bool) {
	switch {
	case strings.HasPrefix(name, "Register") && args > 1 &&
		(strings.HasSuffix(name, "Server") || strings.HasSuffix(name, "HandlerFromEndpoint")),
		strings.HasPrefix(name, "New") && strings.HasSuffix(name, "ServiceHandler"):
		s.Services++
	case name == "ListenAndServe", name == "ListenAndServeTLS", name == "Serve" && args > 0:
		s.Listens++
	}
	if _, ok := goRouteCalls[name]; !ok || args < 2 {
		return
	}
	if routed {
		s.Routes++
		return
	}
	if method && (strings.HasPrefix(name, "Handle") || name == strings.ToUpper(name)) {
		s.Weak++
	}
}

// Names the readers of Go function bodies look for.
const (
	goHTTPImport       = "net/http"
	goGorillaImport    = "github.com/gorilla/mux"
	goHTTPRouterImport = "github.com/julienschmidt/httprouter"
	goClientType       = "Client"
	goContextType      = "Context"
	goFiberCtxType     = "Ctx"
	goHandlerType      = "Handler"
	goHandlerFuncType  = "HandlerFunc"
	goRouterType       = "Router"
)

// goRouteCalls are the router methods of net/http and the common frameworks.
//
//nolint:goconst // the table reads best as the method names it lists.
var goRouteCalls = map[string]struct{}{
	"Handle": {}, "HandleFunc": {}, "Method": {}, "Route": {}, "Mount": {}, "Group": {}, "PathPrefix": {}, "Any": {},
	"GET": {}, "POST": {}, "PUT": {}, "DELETE": {}, "PATCH": {}, "HEAD": {}, "OPTIONS": {},
	"Get": {}, "Post": {}, "Put": {}, "Delete": {}, "Patch": {},
}

// isRouterType reports a router of net/http or of a common framework.
func isRouterType(from, name string) bool {
	switch {
	case from == goHTTPImport:
		return name == "ServeMux"
	case strings.Contains(from, "gin-gonic/gin"):
		return name == "Engine" || name == "RouterGroup" || name == "IRouter" || name == "IRoutes"
	case strings.Contains(from, "labstack/echo"):
		return name == "Echo" || name == "Group"
	case strings.Contains(from, "gofiber/fiber"):
		return name == "App" || name == goRouterType
	case strings.Contains(from, "go-chi/chi"):
		return name == "Mux" || name == goRouterType
	case from == goGorillaImport, from == goHTTPRouterImport:
		return name == goRouterType
	}
	return false
}

// isRouterMaker reports a function that returns one of those routers.
func isRouterMaker(from, name string) bool {
	switch {
	case from == goHTTPImport:
		return name == "NewServeMux"
	case strings.Contains(from, "gin-gonic/gin"):
		return name == constructorNew || name == "Default"
	case strings.Contains(from, "labstack/echo"), strings.Contains(from, "gofiber/fiber"),
		from == goHTTPRouterImport:
		return name == constructorNew
	case strings.Contains(from, "go-chi/chi"), from == goGorillaImport:
		return name == "NewRouter" || name == "NewMux"
	}
	return false
}

// requestShape gathers what a function's parameters say about serving.
type requestShape struct{ writer, request, wraps bool }

func (r *requestShape) add(from, name string) {
	switch {
	case from == goHTTPImport:
		r.writer = r.writer || name == "ResponseWriter"
		r.request = r.request || name == "Request"
		r.wraps = r.wraps || name == goHandlerType || name == goHandlerFuncType
	case strings.Contains(from, "gin-gonic/gin"), strings.Contains(from, "labstack/echo"):
		r.writer = r.writer || name == goContextType
		r.request = r.request || name == goContextType
		r.wraps = r.wraps || name == goHandlerFuncType
	case strings.Contains(from, "gofiber/fiber"):
		r.writer = r.writer || name == goFiberCtxType
		r.request = r.request || name == goFiberCtxType
	}
}
