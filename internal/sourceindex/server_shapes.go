package sourceindex

import (
	"slices"
	"strconv"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// serverShapes counts one Go package's server signs. It needs every file
// before it can tell a handler that answers a request from one that hands the
// request on, because a struct and its methods can sit in different files.
type serverShapes struct {
	signs *ServerSigns
	// fields lists the field names of each struct type the package defines.
	fields map[string][]string
	// given are the struct fields filled from a handler parameter. A field
	// filled by position has its index for a name until result.
	given map[ownField]bool
	// passing are the handlers that call a handler kept in their receiver.
	passing []passingHandler
}

// ownField is a field of a struct type the package defines.
type ownField struct{ owner, name string }

type passingHandler struct {
	to    []ownField
	lines int
	// serves sizes the function that holds the handler, or is zero when those
	// lines are counted already.
	serves int
}

func newServerShapes() *serverShapes {
	return &serverShapes{signs: &ServerSigns{}, fields: map[string][]string{}, given: map[ownField]bool{}}
}

// add reads one file. Generated files are skipped: a stub offers to register a
// service, and only its caller does so.
func (s *serverShapes) add(f *meaning.File) {
	if f.Generated {
		return
	}
	fake := treeStartsTestServer(f)
	for _, decl := range f.Decls {
		if fn, ok := decl.(*meaning.Func); ok && fn.Body != nil {
			s.signs.FuncLines += fn.Lines()
			if !fake {
				s.addFunc(fn)
			}
		}
		if fake {
			continue
		}
		if def, ok := decl.(*meaning.TypeDef); ok {
			s.addFields(def)
		}
		meaning.Walk(decl, func(n meaning.Node) bool {
			if field, ok := n.(*meaning.Field); ok && field.Embedded() {
				_, name := treePlainImported(treeDeref(field.Type))
				s.signs.addEmbedded(name)
			}
			return true
		})
	}
}

// result returns the counts. A handler that hands requests on to a handler its
// struct was given is middleware, like a function that wraps one. One that
// calls a handler the package built itself still answers.
func (s *serverShapes) result() *ServerSigns {
	for _, h := range s.passing {
		answers := true
		for _, field := range h.to {
			answers = answers && !s.wasGiven(field)
		}
		if answers {
			s.signs.Handlers++
			s.signs.HandlerLines += h.lines
			s.signs.ServeLines += h.serves
		}
	}
	s.passing = nil
	return s.signs
}

func (s *serverShapes) wasGiven(field ownField) bool {
	at := slices.Index(s.fields[field.owner], field.name)
	return s.given[field] || at >= 0 && s.given[ownField{field.owner, strconv.Itoa(at)}]
}

func (s *serverShapes) addFields(def *meaning.TypeDef) {
	typ, ok := def.Type.(*meaning.Type)
	if !ok || typ.Form != meaning.FormRecord {
		return
	}
	for _, part := range typ.Inner {
		field, ok := part.(*meaning.Field)
		if !ok {
			continue
		}
		names := field.Names
		if field.Embedded() {
			_, name := treePlainImported(treeDeref(field.Type))
			names = []string{name}
		}
		s.fields[def.Name] = append(s.fields[def.Name], names...)
	}
}

// addGiven records the fields of an own struct that a handler parameter fills.
func (s *serverShapes) addGiven(value *meaning.Collection) {
	typ, ok := value.Type.(*meaning.Type)
	if !ok || !treePlainType(typ) || typ.Package != nil {
		return
	}
	for i, item := range value.Items {
		field := strconv.Itoa(i)
		if pair, ok := item.(*meaning.Pair); ok {
			key, ok := pair.Key.(*meaning.Name)
			if !ok {
				continue
			}
			field, item = key.Text, pair.Value
		}
		if treeIsHandlerParam(item) {
			s.given[ownField{typ.Name, field}] = true
		}
	}
}

func treeIsHandlerParam(n meaning.Node) bool {
	name, ok := n.(*meaning.Name)
	if !ok {
		return false
	}
	param, ok := name.Decl.(*meaning.Param)
	if !ok || param.Rest {
		return false
	}
	from, typ := treePlainImported(param.Type)
	return from == goHTTPImport && (typ == goHandlerType || typ == goHandlerFuncType)
}

func (s *serverShapes) addFunc(fn *meaning.Func) {
	bound, handlers := s.signs.bound(), len(s.passing)
	s.addServing(fn)
	switch {
	case s.signs.bound() > bound:
		s.signs.ServeLines += fn.Lines()
	case len(s.passing) > handlers:
		s.passing[handlers].serves = fn.Lines()
	}
}

// addServing counts what one function does to receive requests.
func (s *serverShapes) addServing(fn *meaning.Func) {
	handles, wraps := treeRequestParams(fn.Params)
	if handles && !wraps {
		s.addHandler(fn, fn.Body, fn.Lines())
	}
	meaning.Walk(fn.Body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Lambda:
			// A literal inside a wrapper is the wrapper's own body, and one
			// inside a handler is counted with it.
			if litHandles, litWraps := treeRequestParams(v.Params); litHandles && !litWraps && !wraps && !handles {
				s.addHandler(fn, v.Body, v.Lines())
			}
		case *meaning.Collection:
			s.addGiven(v)
		case *meaning.Call:
			name, method := treeCalleeName(v)
			if name == fn.Name && fn.Receiver == nil && strings.HasPrefix(name, "Register") {
				return true // offers another package's registration under its own name
			}
			routes := s.signs.Routes
			s.signs.addNamedCall(name, method, len(v.Args), treeHasRoute(v) || treeOnRouter(v))
			if s.signs.Routes > routes && isUpkeepRoute(treeRoutePath(v)) {
				s.signs.Upkeep++
			}
		}
		return true
	})
}

// addHandler counts a handler written in fn, once result knows whether it
// hands its requests on.
func (s *serverShapes) addHandler(fn *meaning.Func, body *meaning.Group, lines int) {
	h := passingHandler{lines: lines}
	if owner, self := treeReceiver(fn); self != "" && body != nil {
		meaning.Walk(body, func(n meaning.Node) bool {
			if call, ok := n.(*meaning.Call); ok && len(call.Args) == 2 {
				if field, ok := treeServedField(call, self); ok {
					h.to = append(h.to, ownField{owner, field})
				}
			}
			return true
		})
	}
	s.passing = append(s.passing, h)
}

// treeRoutePath is the first text written in a route call's first two
// arguments, or "" when none is in sight. A handler written in the call is not
// searched.
func treeRoutePath(call *meaning.Call) string {
	path := ""
	for _, arg := range call.Args[:min(len(call.Args), 2)] {
		meaning.Walk(arg, func(n meaning.Node) bool {
			if lit, ok := n.(*meaning.Literal); ok && lit.Kind == meaning.LiteralString && path == "" {
				path = lit.Value
			}
			_, handler := n.(*meaning.Lambda)
			return !handler && path == ""
		})
	}
	return path
}

// treeReceiver names a method's type and the variable that holds it.
func treeReceiver(fn *meaning.Func) (owner, self string) {
	if fn.Receiver == nil || len(fn.Receiver.Names) != 1 {
		return "", ""
	}
	return treeReceiverName(fn.Receiver), fn.Receiver.Names[0]
}

// treeServedField names the field in self.field.ServeHTTP(w, r) or self.field(w, r).
func treeServedField(call *meaning.Call, self string) (string, bool) {
	m, ok := call.Callee.(*meaning.Member)
	if !ok {
		return "", false
	}
	if inner, ok := m.Of.(*meaning.Member); ok && m.Name == "ServeHTTP" {
		m = inner
	}
	base, ok := m.Of.(*meaning.Name)
	return m.Name, ok && base.Text == self
}

// treeStartsTestServer reports a file that starts net/http's test server: what
// it serves stands in for another system.
func treeStartsTestServer(f *meaning.File) bool {
	found := false
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			if call, ok := n.(*meaning.Call); ok {
				from, name := treeImported(call.Callee)
				found = found || from == "net/http/httptest" && strings.HasSuffix(name, "Server")
			}
			return !found
		})
	}
	return found
}

// treeOnRouter reports a method called on a variable that its own file shows to
// be a router, so the call binds a route even when the path is not in sight.
func treeOnRouter(call *meaning.Call) bool {
	m, ok := call.Callee.(*meaning.Member)
	if !ok {
		return false
	}
	base, ok := m.Of.(*meaning.Name)
	if !ok {
		return false
	}
	switch by := base.Decl.(type) {
	case *meaning.Param:
		return !by.Rest && isRouterType(treePlainImported(treeDeref(by.Type)))
	case *meaning.ValueDef:
		return isRouterType(treePlainImported(treeDeref(by.Type))) || len(by.Values) == 1 && treeMakesRouter(by.Values[0])
	case *meaning.Assign:
		return !by.Each && len(by.Values) == 1 && len(by.Targets) == 1 && treeMakesRouter(by.Values[0])
	}
	return false
}

func treeMakesRouter(n meaning.Node) bool {
	call, ok := n.(*meaning.Call)
	return ok && isRouterMaker(treeImported(call.Callee))
}
