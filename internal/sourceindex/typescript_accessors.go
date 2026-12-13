package sourceindex

import (
	gts "github.com/odvcencio/gotreesitter"
)

// Tree-sitter node types the accessor reader matches.
const (
	tsLexicalDeclaration  = "lexical_declaration"
	tsVariableDeclaration = "variable_declaration"
	tsVariableDeclarator  = "variable_declarator"
	tsFunctionDeclaration = "function_declaration"
	tsArrowFunction       = "arrow_function"
	tsFunctionExpression  = "function_expression"
	tsStatementBlock      = "statement_block"
	tsReturnStatement     = "return_statement"
	tsCallExpression      = "call_expression"
	tsClassDeclaration    = "class_declaration"
)

// tsExportedFunc is an exported function of one file: a function
// declaration, or a variable bound to an arrow function or function
// expression.
type tsExportedFunc struct {
	name string
	fn   *gts.Node
}

// collectTSModuleBindings reads the top-level bindings of one file. It adds
// to vars the exported variables that aren't functions, such as container in
// export const container = new Container(). It adds to accessors the global
// accessors: exported functions whose body returns a module-level variable of
// the same file, such as getContainer returning container. A return of
// v.field, v!, v as T, or a call with no arguments such as v.get() also
// counts. Returns inside nested functions don't count, and nor does a local
// that shadows the variable.
func collectTSModuleBindings(root *gts.Node, lang *gts.Language, src []byte, vars, accessors map[string]struct{}) {
	if root == nil {
		return
	}
	moduleVars := map[string]struct{}{}
	var funcs []tsExportedFunc
	for i := 0; i < root.NamedChildCount(); i++ {
		stmt := root.NamedChild(i)
		if stmt == nil {
			continue
		}
		exported := false
		if stmt.Type(lang) == tsExportStatement {
			exported = true
			stmt = stmt.ChildByFieldName("declaration", lang)
			if stmt == nil {
				continue
			}
		}
		switch stmt.Type(lang) {
		case tsFunctionDeclaration:
			if exported {
				funcs = append(funcs, tsExportedFunc{name: tsFieldName(stmt, lang, src), fn: stmt})
			}
		case tsLexicalDeclaration, tsVariableDeclaration:
			funcs = append(funcs, readTSDeclarators(stmt, lang, src, exported, moduleVars, vars)...)
		}
	}
	for _, f := range funcs {
		if f.name != "" && returnsTSModuleVar(f.fn, lang, src, moduleVars) {
			accessors[f.name] = struct{}{}
		}
	}
}

// readTSDeclarators reads one top-level variable statement. It returns the
// exported functions it binds, and adds every other name to moduleVars, and
// to vars when the statement is exported.
func readTSDeclarators(stmt *gts.Node, lang *gts.Language, src []byte, exported bool, moduleVars, vars map[string]struct{}) []tsExportedFunc {
	var funcs []tsExportedFunc
	for j := 0; j < stmt.NamedChildCount(); j++ {
		decl := stmt.NamedChild(j)
		if decl == nil || decl.Type(lang) != tsVariableDeclarator {
			continue
		}
		name := tsFieldName(decl, lang, src)
		if value := decl.ChildByFieldName("value", lang); isTSFunctionValue(value, lang) {
			if exported {
				funcs = append(funcs, tsExportedFunc{name: name, fn: value})
			}
			continue
		}
		if name == "" {
			continue
		}
		moduleVars[name] = struct{}{}
		if exported {
			vars[name] = struct{}{}
		}
	}
	return funcs
}

func isTSFunctionValue(n *gts.Node, lang *gts.Language) bool {
	if n == nil {
		return false
	}
	switch n.Type(lang) {
	case tsArrowFunction, tsFunctionExpression:
		return true
	}
	return false
}

// returnsTSModuleVar reports a function that returns one of moduleVars that
// none of its own declarations shadows.
func returnsTSModuleVar(fn *gts.Node, lang *gts.Language, src []byte, moduleVars map[string]struct{}) bool {
	body := fn.ChildByFieldName("body", lang)
	if body == nil {
		return false
	}
	locals := map[string]struct{}{}
	collectTSLocals(fn, lang, src, locals)
	isModuleVar := func(expr *gts.Node) bool {
		name := tsReturnedVar(expr, lang, src)
		if name == "" {
			return false
		}
		if _, shadowed := locals[name]; shadowed {
			return false
		}
		_, ok := moduleVars[name]
		return ok
	}
	if body.Type(lang) != tsStatementBlock {
		// An arrow function with an expression body returns that expression.
		return isModuleVar(body)
	}
	found := false
	var walk func(n *gts.Node)
	walk = func(n *gts.Node) {
		if n == nil || found {
			return
		}
		switch n.Type(lang) {
		case tsArrowFunction, tsFunctionExpression, tsFunctionDeclaration, tsClassDeclaration, "class":
			return
		case tsReturnStatement:
			if n.NamedChildCount() > 0 && isModuleVar(n.NamedChild(0)) {
				found = true
			}
			return
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(body)
	return found
}

// collectTSLocals adds the names a function declares: its parameters and
// the variables its body declares, nested functions included.
func collectTSLocals(fn *gts.Node, lang *gts.Language, src []byte, locals map[string]struct{}) {
	var walk func(n *gts.Node)
	walk = func(n *gts.Node) {
		if n == nil {
			return
		}
		switch n.Type(lang) {
		case tsVariableDeclarator:
			if name := tsFieldName(n, lang, src); name != "" {
				locals[name] = struct{}{}
			}
		case "required_parameter", "optional_parameter":
			if p := n.ChildByFieldName("pattern", lang); p != nil && p.Type(lang) == tsIdentifierNode {
				locals[p.Text(src)] = struct{}{}
			}
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i))
		}
	}
	if params := fn.ChildByFieldName("parameters", lang); params != nil {
		walk(params)
	}
	if param := fn.ChildByFieldName("parameter", lang); param != nil && param.Type(lang) == tsIdentifierNode {
		locals[param.Text(src)] = struct{}{}
	}
	walk(fn.ChildByFieldName("body", lang))
}

// tsReturnedVar returns the variable an expression reads, through
// parentheses, v!, v as T, v satisfies T, v.field and a call with no
// arguments such as v.get(), or "" for any other expression.
func tsReturnedVar(expr *gts.Node, lang *gts.Language, src []byte) string {
	for expr != nil {
		switch expr.Type(lang) {
		case tsIdentifierNode:
			return expr.Text(src)
		case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression":
			expr = expr.NamedChild(0)
		case tsMemberExpression:
			expr = expr.ChildByFieldName("object", lang)
		case tsCallExpression:
			args := expr.ChildByFieldName("arguments", lang)
			fn := expr.ChildByFieldName("function", lang)
			if args == nil || args.NamedChildCount() != 0 || fn == nil || fn.Type(lang) != tsMemberExpression {
				return ""
			}
			expr = fn.ChildByFieldName("object", lang)
		default:
			return ""
		}
	}
	return ""
}
