package sourceindex

import (
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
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
func collectPythonAccessors(body []meaning.Node, accessors map[string]struct{}) {
	bindings := map[string]struct{}{}
	pyModuleBindings(body, bindings)
	if len(bindings) == 0 {
		return
	}
	var typed []*meaning.Func
	for _, st := range body {
		fn, ok := st.(*meaning.Func)
		if !ok || !isPublicPythonName(fn.Name) {
			continue
		}
		switch {
		case returnsPyModuleBinding(fn.Body.Inner, bindings):
			accessors[fn.Name] = struct{}{}
		case len(fn.Results) > 0 && IsPythonContainerName(exprName(fn.Results[0].Type)):
			typed = append(typed, fn)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, fn := range typed {
			if _, done := accessors[fn.Name]; done {
				continue
			}
			if declaresPyGlobalBinding(fn.Body.Inner, bindings) || returnsPyAccessorCall(fn.Body.Inner, accessors) {
				accessors[fn.Name] = struct{}{}
				changed = true
			}
		}
	}
}

// declaresPyGlobalBinding reports a function body that declares one of the
// module-level bindings global, so it reads or sets the shared instance.
func declaresPyGlobalBinding(body []meaning.Node, bindings map[string]struct{}) bool {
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
func returnsPyAccessorCall(body []meaning.Node, accessors map[string]struct{}) bool {
	for _, st := range body {
		if ret, ok := st.(*meaning.Return); ok {
			if call, ok := pyOnly(ret.Values).(*meaning.Call); ok {
				if name, ok := call.Callee.(*meaning.Name); ok {
					if _, ok := accessors[name.Text]; ok {
						return true
					}
				}
			}
			continue
		}
		for _, b := range pyStatementBodies(st) {
			if returnsPyAccessorCall(b, accessors) {
				return true
			}
		}
	}
	return false
}

// pyModuleBindings adds the names a module binds by assignment at module
// level, including in module-level if, try, with and loop blocks.
func pyModuleBindings(body []meaning.Node, out map[string]struct{}) {
	for _, st := range body {
		if a, ok := st.(*meaning.Assign); ok {
			for _, t := range a.Targets {
				addPyTargetNames(t, out)
			}
			continue
		}
		for _, b := range pyStatementBodies(st) {
			pyModuleBindings(b, out)
		}
	}
}

func addPyTargetNames(target meaning.Node, out map[string]struct{}) {
	switch t := target.(type) {
	case *meaning.Name:
		out[t.Text] = struct{}{}
	case *meaning.Collection:
		for _, e := range t.Items {
			addPyTargetNames(e, out)
		}
	case *meaning.Spread:
		addPyTargetNames(t.Of, out)
	}
}

// returnsPyModuleBinding reports a function body that returns a module-level
// binding it doesn't shadow.
func returnsPyModuleBinding(body []meaning.Node, bindings map[string]struct{}) bool {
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
func pyFunctionScope(body []meaning.Node, globals, locals map[string]struct{}, returned *[]string) {
	for _, st := range body {
		switch n := st.(type) {
		case *meaning.Outer:
			if n.Module {
				for _, name := range n.Names {
					globals[name] = struct{}{}
				}
			}
		case *meaning.Assign:
			for _, t := range n.Targets {
				addPyTargetNames(t, locals)
			}
		case *meaning.Operation:
			if n.Stores && len(n.Operands) > 0 {
				addPyTargetNames(n.Operands[0], locals)
			}
		case *meaning.Return:
			if name := pyReturnedBinding(pyOnly(n.Values)); name != "" {
				*returned = append(*returned, name)
			}
		default:
			for _, b := range pyStatementBodies(st) {
				pyFunctionScope(b, globals, locals, returned)
			}
		}
	}
}

// pyReturnedBinding returns the name a return value reads: v, v.field, or
// v.get() with no arguments. It returns "" for anything else.
func pyReturnedBinding(n meaning.Node) string {
	if call, ok := n.(*meaning.Call); ok {
		attr, member := call.Callee.(*meaning.Member)
		if len(call.Args) > 0 || !member {
			return ""
		}
		n = attr
	}
	for {
		switch v := n.(type) {
		case *meaning.Name:
			return v.Text
		case *meaning.Member:
			n = v.Of
		default:
			return ""
		}
	}
}
