package sourceindex

import "github.com/behaviorengineering/typology/internal/meaning"

// tsExportedFunc is an exported function of one file: a function
// declaration, or a variable bound to an anonymous function.
type tsExportedFunc struct {
	name string
	meaning.Signature
	body *meaning.Group
}

// collectTSModuleBindings reads the top-level bindings of one file. It adds
// to vars the exported variables that aren't functions, such as container in
// export const container = new Container(). It adds to accessors the global
// accessors: exported functions whose body returns a module-level variable of
// the same file, such as getContainer returning container. A return of
// v.field, v!, v as T, or a call with no arguments such as v.get() also
// counts. Returns inside nested functions don't count, and nor does a local
// that shadows the variable.
func collectTSModuleBindings(f *meaning.File, src []byte, vars, accessors map[string]struct{}) {
	b := tsModuleBindings{src: src, vars: vars, moduleVars: map[string]struct{}{}}
	for _, decl := range f.Decls {
		if e, ok := decl.(*meaning.Export); ok {
			for _, d := range e.Decls {
				b.add(d, true)
			}
			continue
		}
		b.add(decl, false)
	}
	for _, fn := range b.funcs {
		if fn.name != "" && fn.body != nil && fn.returnsOneOf(b.moduleVars) {
			accessors[fn.name] = struct{}{}
		}
	}
}

// tsModuleBindings holds the exported functions of one file and the names of
// its top-level variables.
type tsModuleBindings struct {
	src              []byte
	funcs            []tsExportedFunc
	vars, moduleVars map[string]struct{}
}

func (b *tsModuleBindings) add(decl meaning.Node, exported bool) {
	switch v := decl.(type) {
	case *meaning.Func:
		if exported {
			b.funcs = append(b.funcs, tsExportedFunc{name: v.Name, Signature: v.Signature, body: v.Body})
		}
	case *meaning.Assign:
		if !v.Declares || v.Elsewhere {
			return
		}
		name := tsVariableName(v, b.src)
		if fn := tsAssignedFunc(v); fn != nil {
			if exported {
				b.funcs = append(b.funcs, tsExportedFunc{name: name, Signature: fn.Signature, body: fn.Body})
			}
			return
		}
		if name == "" {
			return
		}
		b.moduleVars[name] = struct{}{}
		if exported {
			b.vars[name] = struct{}{}
		}
	}
}

// tsVariableName returns the name a variable is declared with. A variable that
// takes a value apart, such as const { a, b } = c, goes by its whole pattern.
func tsVariableName(a *meaning.Assign, src []byte) string {
	if len(a.Targets) != 1 {
		return ""
	}
	return tsSource(src, a.Targets[0])
}

// tsAssignedFunc returns the anonymous function a variable is bound to, or nil.
func tsAssignedFunc(a *meaning.Assign) *meaning.Lambda {
	if len(a.Values) != 1 {
		return nil
	}
	fn, ok := a.Values[0].(*meaning.Lambda)
	if !ok {
		return nil
	}
	return fn
}

// returnsOneOf reports a function that returns one of moduleVars that none of
// its own declarations shadows.
func (f tsExportedFunc) returnsOneOf(moduleVars map[string]struct{}) bool {
	locals := f.locals()
	isModuleVar := func(expr meaning.Node) bool {
		name := tsReturnedVar(expr)
		if _, shadowed := locals[name]; shadowed {
			return false
		}
		_, ok := moduleVars[name]
		return ok
	}
	if !f.body.Block {
		// An arrow function with an expression body returns that expression.
		return len(f.body.Inner) == 1 && isModuleVar(f.body.Inner[0])
	}
	found := false
	meaning.Walk(f.body, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Lambda, *meaning.Func, *meaning.TypeDef:
			return false
		case *meaning.Return:
			found = found || len(v.Values) == 1 && isModuleVar(v.Values[0])
			return false
		}
		return !found
	})
	return found
}

// locals returns the names the function declares: its parameters and the
// variables its body declares, nested functions included.
func (f tsExportedFunc) locals() map[string]struct{} {
	out := map[string]struct{}{}
	add := func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Param:
			for _, name := range v.Names {
				out[name] = struct{}{}
			}
		case *meaning.Assign:
			if name, ok := tsDeclaredName(v); ok {
				out[name] = struct{}{}
			}
		}
		return true
	}
	for _, p := range f.Params {
		meaning.Walk(p, add)
	}
	meaning.Walk(f.body, add)
	return out
}

// tsDeclaredName returns the one plain name an assignment declares.
func tsDeclaredName(a *meaning.Assign) (string, bool) {
	if !a.Declares || len(a.Targets) != 1 {
		return "", false
	}
	name, ok := a.Targets[0].(*meaning.Name)
	if !ok {
		return "", false
	}
	return name.Text, true
}

// tsReturnedVar returns the variable an expression reads, through
// parentheses, v!, v as T, v satisfies T, v.field and a call with no
// arguments such as v.get(), or "" for any other expression.
func tsReturnedVar(expr meaning.Node) string {
	for {
		switch v := expr.(type) {
		case *meaning.Name:
			return v.Text
		case *meaning.Assertion:
			expr = v.Value
		case *meaning.Member:
			expr = v.Of
		case *meaning.Call:
			fn, ok := v.Callee.(*meaning.Member)
			if !ok || v.New || len(v.Args) != 0 {
				return ""
			}
			expr = fn.Of
		default:
			return ""
		}
	}
}
