package sourceindex

import (
	"go/ast"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// shapeCall says what to do with a package that looks like a shape.
type shapeCall int

const (
	shapeNo    shapeCall = iota // not a shape
	shapeDoubt                  // looks like one, but its evidence conflicts
	shapeYes                    // a shape
)

// goWorkRemoves is how many signs of work take the dto role off a Go package.
// One sign is too weak to decide: on 138 audited Go packages, 9 of the 14
// with a single sign were read as data, against 1 of the 50 with more.
const goWorkRemoves = 2

// maxWorkSigns caps the signs a package keeps as evidence.
const maxWorkSigns = 8

// judgeShape decides whether a package is a shape, and returns the signs of
// real work behind a doubt. Each language shows work in its own way:
//
//   - Go: in what function bodies do, which names do not tell apart.
//     ParsePackage unpacks an archive and SetFiles sets a field.
//   - Python: a function or a method beyond a data method is a doubt only,
//     because schema classes carry small helpers and validators.
//   - TypeScript: an exported class with behaviour, a default-exported
//     function, class or component, or no exported type at all.
func judgeShape(ev PackageEvidence) (shapeCall, []string) {
	if !looksLikeShapePackage(ev) {
		return shapeNo, nil
	}
	switch ev.Language {
	case LangPython:
		if signs := pythonWorkSigns(ev); len(signs) > 0 {
			return shapeDoubt, signs
		}
	case LangTypeScript:
		if ev.DefaultExportsBehaviour || len(behaviourTypes(ev.ExportedMethods)) > 0 || shapeDeclCount(ev) == 0 {
			return shapeNo, nil
		}
	default:
		switch n := len(ev.WorkSigns); {
		case n >= goWorkRemoves:
			return shapeNo, nil
		case n > 0:
			return shapeDoubt, ev.WorkSigns
		}
	}
	return shapeYes, nil
}

// pythonWorkSigns lists what a data-only Python package would not have.
func pythonWorkSigns(ev PackageEvidence) []string {
	var signs []string
	for _, s := range []struct {
		on   bool
		name string
	}{
		{ev.ClientConstructor, "client_constructor"},
		{ev.ImportsHTTPFramework, "imports_http_framework"},
		{ev.ImportsOTel, "imports_otel"},
		{ev.JobRunLoop, "job_run_loop"},
		{ev.ConfigSurface, "config_surface"},
		{ev.ImportsExternalDriver, "imports_external_driver"},
		{len(ev.FrameworkUses) > 0, "uses_container_framework"},
	} {
		if s.on {
			signs = append(signs, s.name)
		}
	}
	for _, m := range ev.ExportedMethods {
		if _, name, _ := strings.Cut(m, "."); !isDataMethod(name) {
			signs = append(signs, "method:"+m)
		}
	}
	for _, f := range ev.ExportedFuncs {
		signs = append(signs, "func:"+f)
	}
	return signs[:min(len(signs), maxWorkSigns)]
}

// goPurePackages are the standard-library packages a data helper may call:
// they convert, compare and format values, and reach nothing outside memory.
var goPurePackages = map[string]struct{}{
	"strings": {}, "strconv": {}, "fmt": {}, "errors": {}, "time": {}, "sort": {},
	"slices": {}, "maps": {}, "cmp": {}, "bytes": {}, "regexp": {}, "reflect": {},
	"path": {}, "math": {}, "math/bits": {}, "math/big": {}, "unicode": {},
	"unicode/utf8": {}, "encoding": {}, "encoding/json": {}, "encoding/xml": {},
	"encoding/hex": {}, "encoding/base64": {}, "net/url": {}, "net/netip": {},
}

// goWorkShapes collects the signs of work in a Go package's function bodies.
type goWorkShapes struct {
	goroutine, channel, context bool
	calls                       map[string]struct{}
}

func newGoWorkShapes() *goWorkShapes {
	return &goWorkShapes{calls: map[string]struct{}{}}
}

// add reads every function body of a file, and the function literals held in
// package variables, where a command keeps its work.
func (w *goWorkShapes) add(file *ast.File) {
	imports := fileImports(file)
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			w.body(d.Type, d.Body, imports)
		case *ast.GenDecl:
			ast.Inspect(d, func(n ast.Node) bool {
				lit, ok := n.(*ast.FuncLit)
				if ok {
					w.body(lit.Type, lit.Body, imports)
				}
				return !ok
			})
		}
	}
}

// fileImports maps the name a file uses for each import to its path.
func fileImports(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := goImportName(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = p
	}
	return imports
}

func (w *goWorkShapes) body(typ *ast.FuncType, body *ast.BlockStmt, imports map[string]string) {
	if body == nil {
		return
	}
	if typ.Params != nil {
		for _, p := range typ.Params.List {
			if from, name := importedName(p.Type, imports); from == "context" && name == goContextType {
				w.context = true
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.GoStmt:
			w.goroutine = true
		case *ast.SendStmt, *ast.SelectStmt:
			w.channel = true
		case *ast.UnaryExpr:
			if v.Op == token.ARROW {
				w.channel = true
			}
		case *ast.CallExpr:
			w.addCall(importedName(v.Fun, imports))
		}
		return true
	})
}

func (w *goWorkShapes) addCall(from, name string) {
	if _, pure := goPurePackages[from]; from != "" && !pure {
		w.calls[from+"."+name] = struct{}{}
	}
}

// result returns the signs in a stable order, at most maxWorkSigns.
func (w *goWorkShapes) result() []string {
	var signs []string
	if w.goroutine {
		signs = append(signs, "starts_goroutine")
	}
	if w.channel {
		signs = append(signs, "uses_channel")
	}
	if w.context {
		signs = append(signs, "takes_context")
	}
	for _, c := range sortedKeys(w.calls) {
		signs = append(signs, "calls:"+c)
	}
	return slices.Clip(signs[:min(len(signs), maxWorkSigns)])
}

// importedName splits pkg.Name into its import path and name, or returns
// empty strings when expr is not a name from an imported package.
func importedName(expr ast.Expr, imports map[string]string) (from, name string) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || imports[id.Name] == "" {
		return "", ""
	}
	return imports[id.Name], sel.Sel.Name
}

var goMajorVersion = regexp.MustCompile(`^v\d+$`)

// goImportName guesses the package name of an import without an alias: the
// last path segment, without a major version or a go- prefix.
func goImportName(importPath string) string {
	base := path.Base(importPath)
	if goMajorVersion.MatchString(base) {
		base = path.Base(path.Dir(importPath))
	}
	if i := strings.Index(base, ".v"); i > 0 {
		base = base[:i]
	}
	return strings.TrimPrefix(base, "go-")
}

var (
	tsDefaultDirect = regexp.MustCompile(`(?m)^\s*export\s+default\s+(async\s+)?(function|class|\(|[A-Za-z_$][\w$]*\s*=>|[\w$.]*(memo|forwardRef|observer|connect)\b)`)
	tsDefaultName   = regexp.MustCompile(`(?m)^\s*export\s+(?:default\s+([A-Za-z_$][\w$]*)\s*;?\s*$|\{\s*([A-Za-z_$][\w$]*)\s+as\s+default)`)
)

// tsDefaultExportsBehaviour reports a file whose default export is a
// function, a class or a component. The declaration walk keeps no name for a
// default export, so a page component would pass for a file without exports.
func tsDefaultExportsBehaviour(src string) bool {
	if tsDefaultDirect.MatchString(src) {
		return true
	}
	for _, m := range tsDefaultName.FindAllStringSubmatch(src, -1) {
		name := regexp.QuoteMeta(m[1] + m[2])
		declared := regexp.MustCompile(`(?m)\b(function\*?|class)\s+` + name + `\b|\b(const|let|var)\s+` + name +
			`\b[^\n]*(=>|=\s*(async\s*)?(\(|function\b|<)|\b(memo|forwardRef|observer|connect|styled)\b)`)
		if declared.MatchString(src) {
			return true
		}
	}
	return false
}
