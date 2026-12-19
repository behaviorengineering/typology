package sourceindex

import (
	"strings"

	"github.com/tamnd/gopapy/v2/parser2"
)

// pyLifecycleNames are the functions that start or stop a Python container
// besides a creator such as create_container.
var pyLifecycleNames = lifecycleSet("set_default")

// pyCreatorPrefixes start the name of a function that builds or starts a
// container, such as create_container or init_runtime.
var pyCreatorPrefixes = []string{"create_", "build_", "make_", "init_", "setup_"}

// pyContainerWords are the words a Python container binding is named by or
// ends in: the shared words, and injector for a dependency-injection library.
var pyContainerWords = append(append([]string{}, containerWords...), "injector")

// IsPythonContainerName reports a binding a Python container goes by:
// container, runtime or injector, or a name ending in one of them, in any
// case and with any leading underscores, such as _container, app_runtime,
// AppContainer or Injector.
func IsPythonContainerName(name string) bool {
	lower := strings.ToLower(strings.TrimLeft(name, "_"))
	for _, w := range pyContainerWords {
		if strings.HasSuffix(lower, w) {
			return true
		}
	}
	return false
}

// IsPythonContainerLifecycle reports a function that builds, starts or stops
// a Python container: init, initialize, bootstrap, boot, start, shutdown,
// set_default, or create_, build_, make_, init_ or setup_ followed by a
// container name, such as create_container.
func IsPythonContainerLifecycle(name string) bool {
	if _, ok := pyLifecycleNames[name]; ok {
		return true
	}
	for _, prefix := range pyCreatorPrefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok && IsPythonContainerName(rest) {
			return true
		}
	}
	return false
}

// hasPyContainerShape reports a Python container: a module singleton, where
// the package binds a container-named instance at module level, or exports a
// global accessor named for one, beside a lifecycle function; or a class
// that subclasses a dependency-injector container.
func hasPyContainerShape(ev PackageEvidence) bool {
	return len(ev.ContainerClasses) > 0 || hasPyContainerBinding(ev) && hasPyContainerLifecycle(ev)
}

func hasPyContainerBinding(ev PackageEvidence) bool {
	for _, names := range [][]string{ev.ExportedVars, ev.GlobalAccessors} {
		for _, name := range names {
			if IsPythonContainerName(name) {
				return true
			}
		}
	}
	return false
}

func hasPyContainerLifecycle(ev PackageEvidence) bool {
	for _, name := range ev.ExportedFuncs {
		if IsPythonContainerLifecycle(name) {
			return true
		}
	}
	return false
}

// collectPythonAccessors adds to accessors the global accessors of one file:
// public module-level functions that return a module-level binding of the
// same file, such as get_container returning _container. A return of
// v.field, or of a call with no arguments such as v.get(), also counts.
// Returns inside nested functions and classes don't count, and nor does a
// local that shadows the binding without a global statement.
//
// A public function annotated to return a container type, such as
// get_injector() -> Injector, is an accessor too when it declares one of the
// module-level bindings global, or when it returns a call to another
// accessor of the file, such as get_global_injector returning get_injector().
func collectPythonAccessors(body []parser2.Stmt, accessors map[string]struct{}) {
	bindings := map[string]struct{}{}
	pyModuleBindings(body, bindings)
	if len(bindings) == 0 {
		return
	}
	var typed []pyTypedFunc
	for _, st := range body {
		var fn pyTypedFunc
		switch f := st.(type) {
		case *parser2.FunctionDef:
			fn = pyTypedFunc{name: f.Name, body: f.Body, returns: f.Returns}
		case *parser2.AsyncFunctionDef:
			fn = pyTypedFunc{name: f.Name, body: f.Body, returns: f.Returns}
		default:
			continue
		}
		if !isPublicPythonName(fn.name) {
			continue
		}
		switch {
		case returnsPyModuleBinding(fn.body, bindings):
			accessors[fn.name] = struct{}{}
		case fn.returns != nil && IsPythonContainerName(exprName(fn.returns)):
			typed = append(typed, fn)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, fn := range typed {
			if _, done := accessors[fn.name]; done {
				continue
			}
			if declaresPyGlobalBinding(fn.body, bindings) || returnsPyAccessorCall(fn.body, accessors) {
				accessors[fn.name] = struct{}{}
				changed = true
			}
		}
	}
}

// pyTypedFunc is a public module-level function with its return annotation.
type pyTypedFunc struct {
	name    string
	body    []parser2.Stmt
	returns parser2.Expr
}

// declaresPyGlobalBinding reports a function body that declares one of the
// module-level bindings global, so it reads or sets the shared instance.
func declaresPyGlobalBinding(body []parser2.Stmt, bindings map[string]struct{}) bool {
	globals := map[string]struct{}{}
	pyFunctionScope(body, globals, map[string]struct{}{}, new([]string))
	for name := range globals {
		if _, ok := bindings[name]; ok {
			return true
		}
	}
	return false
}

// returnsPyAccessorCall reports a function body with a return of a call to
// one of accessors, with any arguments.
func returnsPyAccessorCall(body []parser2.Stmt, accessors map[string]struct{}) bool {
	for _, st := range body {
		if ret, ok := st.(*parser2.Return); ok {
			if call, ok := ret.Value.(*parser2.Call); ok {
				if name, ok := call.Func.(*parser2.Name); ok {
					if _, ok := accessors[name.Id]; ok {
						return true
					}
				}
			}
			continue
		}
		bodies := nestedPythonBodies(st)
		if n, ok := st.(*parser2.If); ok {
			bodies = [][]parser2.Stmt{n.Body, n.Orelse}
		}
		for _, b := range bodies {
			if returnsPyAccessorCall(b, accessors) {
				return true
			}
		}
	}
	return false
}

// pyModuleBindings adds the names a module binds by assignment at module
// level, including in module-level if, try, with and loop blocks.
func pyModuleBindings(body []parser2.Stmt, out map[string]struct{}) {
	for _, st := range body {
		switch n := st.(type) {
		case *parser2.Assign:
			for _, t := range n.Targets {
				addPyTargetNames(t, out)
			}
		case *parser2.AnnAssign:
			addPyTargetNames(n.Target, out)
		case *parser2.If:
			pyModuleBindings(n.Body, out)
			pyModuleBindings(n.Orelse, out)
		default:
			for _, b := range nestedPythonBodies(st) {
				pyModuleBindings(b, out)
			}
		}
	}
}

func addPyTargetNames(target parser2.Expr, out map[string]struct{}) {
	switch t := target.(type) {
	case *parser2.Name:
		out[t.Id] = struct{}{}
	case *parser2.Tuple:
		for _, e := range t.Elts {
			addPyTargetNames(e, out)
		}
	case *parser2.List:
		for _, e := range t.Elts {
			addPyTargetNames(e, out)
		}
	case *parser2.Starred:
		addPyTargetNames(t.Value, out)
	}
}

// returnsPyModuleBinding reports a function body that returns a module-level
// binding it doesn't shadow.
func returnsPyModuleBinding(body []parser2.Stmt, bindings map[string]struct{}) bool {
	globals := map[string]struct{}{}
	locals := map[string]struct{}{}
	var returned []string
	pyFunctionScope(body, globals, locals, &returned)
	for _, name := range returned {
		if _, ok := bindings[name]; !ok {
			continue
		}
		_, global := globals[name]
		if _, local := locals[name]; local && !global {
			continue
		}
		return true
	}
	return false
}

// pyFunctionScope reads one function body, without entering nested def or
// class statements. It collects the names declared global, the names the
// body assigns, and the base name of each returned value.
func pyFunctionScope(body []parser2.Stmt, globals, locals map[string]struct{}, returned *[]string) {
	for _, st := range body {
		switch n := st.(type) {
		case *parser2.Global:
			for _, name := range n.Names {
				globals[name] = struct{}{}
			}
		case *parser2.Assign:
			for _, t := range n.Targets {
				addPyTargetNames(t, locals)
			}
		case *parser2.AnnAssign:
			addPyTargetNames(n.Target, locals)
		case *parser2.AugAssign:
			addPyTargetNames(n.Target, locals)
		case *parser2.Return:
			if name := pyReturnedBinding(n.Value); name != "" {
				*returned = append(*returned, name)
			}
		case *parser2.If:
			pyFunctionScope(n.Body, globals, locals, returned)
			pyFunctionScope(n.Orelse, globals, locals, returned)
		default:
			for _, b := range nestedPythonBodies(st) {
				pyFunctionScope(b, globals, locals, returned)
			}
		}
	}
}

// pyReturnedBinding returns the name a return value reads: v, v.field, or
// v.get() with no arguments. It returns "" for anything else.
func pyReturnedBinding(e parser2.Expr) string {
	if call, ok := e.(*parser2.Call); ok {
		if len(call.Args) > 0 || len(call.Keywords) > 0 {
			return ""
		}
		attr, ok := call.Func.(*parser2.Attribute)
		if !ok {
			return ""
		}
		e = attr
	}
	for {
		switch n := e.(type) {
		case *parser2.Name:
			return n.Id
		case *parser2.Attribute:
			e = n.Value
		default:
			return ""
		}
	}
}
