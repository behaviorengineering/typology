package sourceindex

import (
	"slices"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// treeWork reads every function body of a file, and the function literals held
// in package variables, where a command keeps its work.
func treeWork(w *goWorkShapes, f *meaning.File) {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*meaning.Func); ok {
			treeWorkBody(w, fn.Signature, fn.Body)
			continue
		}
		meaning.Walk(decl, func(n meaning.Node) bool {
			lit, ok := n.(*meaning.Lambda)
			if ok {
				treeWorkBody(w, lit.Signature, lit.Body)
			}
			return !ok
		})
	}
}

func treeWorkBody(w *goWorkShapes, sig meaning.Signature, body *meaning.Group) {
	if body == nil {
		return
	}
	for _, p := range sig.Params {
		if from, name := treePlainImported(p.Type); from == "context" && name == goContextType && !p.Rest {
			w.context = true
		}
	}
	meaning.Walk(body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Background:
			w.goroutine = true
		case *meaning.Channel:
			w.channel = true
		case *meaning.Call:
			if len(v.TypeArgs) == 0 {
				w.addCall(treeImported(v.Callee))
			}
		}
		return true
	})
}

// treeServer reads one file's functions. Generated files are skipped: a stub
// offers to register a service, and only its caller does so.
func treeServer(s *ServerSigns, f *meaning.File) {
	if f.Generated {
		return
	}
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			if field, ok := n.(*meaning.Field); ok && field.Embedded() {
				_, name := treePlainImported(treeDeref(field.Type))
				s.addEmbedded(name)
			}
			return true
		})
		if fn, ok := decl.(*meaning.Func); ok && fn.Body != nil {
			treeServerFunc(s, fn)
		}
	}
}

func treeServerFunc(s *ServerSigns, fn *meaning.Func) {
	s.FuncLines += fn.Lines()
	handles, wraps := treeRequestParams(fn.Params)
	if handles && !wraps {
		s.Handlers++
		s.HandlerLines += fn.Lines()
	}
	meaning.Walk(fn.Body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Lambda:
			// A literal inside a wrapper is the wrapper's own body, and one
			// inside a handler is counted with it.
			if litHandles, litWraps := treeRequestParams(v.Params); litHandles && !litWraps && !wraps && !handles {
				s.Handlers++
				s.HandlerLines += v.Lines()
			}
		case *meaning.Call:
			name, method := treeCalleeName(v)
			s.addNamedCall(name, method, len(v.Args), treeHasRoute(v.Args))
		}
		return true
	})
}

// treeRequestParams reports whether a function takes a request with its response
// writer, or a framework's context for both, and whether it takes a handler to
// wrap.
func treeRequestParams(params []*meaning.Param) (handles, wraps bool) {
	var shape requestShape
	for _, p := range params {
		if !p.Rest {
			shape.add(treePlainImported(treeDeref(p.Type)))
		}
	}
	return shape.writer && shape.request, shape.wraps
}

// treeHasRoute reports a route path among a call's first two arguments.
func treeHasRoute(args []meaning.Node) bool {
	for _, arg := range args[:min(len(args), 2)] {
		if lit, ok := arg.(*meaning.Literal); ok && lit.Kind == meaning.LiteralString &&
			(strings.Contains(lit.Value, "/") || lit.Value == "") {
			return true
		}
	}
	return false
}

// treeAdapter reads one file. Generated files are skipped: a stub offers a
// client, and only its caller uses it.
func treeAdapter(s *AdapterSigns, f *meaning.File) {
	if f.Generated {
		return
	}
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			s.addUse(treeImported(n))
			return true
		})
		fn, ok := decl.(*meaning.Func)
		if !ok || fn.Body == nil {
			continue
		}
		s.FuncLines += fn.Lines()
		if fn.Receiver != nil && fn.Name == "RoundTrip" {
			s.Sends++
		}
		before := s.calls()
		meaning.Walk(fn.Body, func(n meaning.Node) bool {
			if call, ok := n.(*meaning.Call); ok && len(call.TypeArgs) == 0 {
				treeAdapterCall(s, call)
			}
			return true
		})
		if s.calls() > before {
			s.CallLines += fn.Lines()
		}
	}
}

func treeAdapterCall(s *AdapterSigns, call *meaning.Call) {
	if from, name := treeImported(call.Callee); from != "" {
		s.addPackageCall(from, name)
		return
	}
	if m, ok := call.Callee.(*meaning.Member); ok {
		s.addMethodCall(m.Name, len(call.Args), func() bool { return treeIsOnceDo(m, call.Args[0]) })
	}
}

// treeIsOnceDo tells sync.Once's Do from an HTTP client's.
func treeIsOnceDo(m *meaning.Member, arg meaning.Node) bool {
	if _, ok := arg.(*meaning.Lambda); ok {
		return true
	}
	switch of := m.Of.(type) {
	case *meaning.Name:
		return isOnceName(of.Text)
	case *meaning.Member:
		return isOnceName(of.Name)
	}
	return false
}

// treeCommand reads one file. Generated files are skipped.
func treeCommand(s *CommandSigns, f *meaning.File) {
	if f.Generated {
		return
	}
	groups := map[meaning.Span]int{} // statement -> commands built in it
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *meaning.ValueDef:
			groups[d.Statement] += treeCommandBuilds(d)
		case *meaning.Func:
			treeCommandFunc(s, d)
		}
	}
	for statement, builds := range groups {
		if builds > 0 {
			s.addCode(statement.Lines(), builds, true)
		}
	}
}

func treeCommandFunc(s *CommandSigns, fn *meaning.Func) {
	if fn.Body == nil {
		return
	}
	runs := fn.Receiver != nil && runsCommand(fn.Name, treeSignature(fn.Signature))
	if runs {
		s.Runs++
	}
	s.addCode(fn.Lines(), treeCommandBuilds(fn), runs || slices.ContainsFunc(fn.Params, func(p *meaning.Param) bool {
		return !p.Rest && isCommandParam(treePlainImported(treeDeref(p.Type)))
	}))
}

func treeCommandBuilds(root meaning.Node) int {
	builds := 0
	meaning.Walk(root, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Collection:
			if isCommandValue(treePlainImported(v.Type)) {
				builds++
			}
		case *meaning.Call:
			if len(v.TypeArgs) == 0 && buildsProgram(treeImported(v.Callee)) {
				builds++
			}
		}
		return true
	})
	return builds
}
