package sourceindex

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/behaviorengineering/typology/internal/gitignored"
	"github.com/behaviorengineering/typology/internal/pyrepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
	"github.com/tamnd/gopapy/v2/parser2"
)

// BuildPython scans Python packages under repoRoot and returns an Index plus
// first-party import graph. Parsing uses pure-Go gopapy (no CPython).
func BuildPython(repoRoot string) (Index, map[string][]string, error) {
	repo := strings.TrimSpace(repoRoot)
	if repo == "" {
		return Index{}, nil, terrors.New(terrors.CodeInvalid, "sourceindex.BuildPython", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Index{}, nil, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.BuildPython", "abs repo").
			With("repo", repo)
	}
	if resolved, err := filepath.EvalSymlinks(absRepo); err == nil {
		absRepo = resolved
	}
	roots, err := pyrepo.FindRoots(absRepo)
	if err != nil {
		return Index{}, nil, err
	}
	if len(roots) == 0 {
		return Index{Packages: map[string]PackageEvidence{}}, map[string][]string{}, nil
	}

	index := Index{Packages: make(map[string]PackageEvidence)}
	names := newPythonNameScopes()
	imports := map[string][]pythonImport{} // package path -> imports its files make
	uses := map[string]map[pyImportKey]*pyRawUse{}
	modules := map[string]map[string]struct{}{}
	for _, root := range roots {
		pkgs, err := listPythonPackages(absRepo, root.Dir)
		if err != nil {
			return Index{}, nil, err
		}
		for _, pkg := range pkgs {
			ev, imps, raw, err := scanPythonPackage(absRepo, pkg)
			if err != nil {
				return Index{}, nil, err
			}
			key := normalizePath(ev.Path)
			index.Packages[key] = ev
			imports[key] = imps
			uses[key] = raw
			modules[key] = pythonModuleStems(pkg.Files)
			names.add(root.Dir, pkg, key)
		}
	}

	graph, unresolved := collectPythonImportGraph(index, imports, names)
	dropImportedMainGuards(index, graph, pythonCommandPackages(roots, names, modules))
	for path, n := range unresolved {
		ev := index.Packages[path]
		ev.UnresolvedRelativeImports = n
		index.Packages[path] = ev
	}
	for path, byTarget := range pythonImportUses(index, graph, uses, names, modules) {
		ev := index.Packages[path]
		ev.ImportUses = byTarget
		index.Packages[path] = ev
	}
	for path, raw := range uses {
		fw := pyFrameworkUses(raw, names.all.byFirst)
		if fw == nil {
			continue
		}
		ev := index.Packages[path]
		ev.FrameworkUses = fw
		index.Packages[path] = ev
		if _, ok := graph[path]; !ok {
			// A package whose only imports are frameworks still needs a
			// node, so the assembly graph can draw its framework edges.
			graph[path] = nil
		}
	}
	return index, graph, nil
}

// dropImportedMainGuards takes the entrypoint mark off a package that has an
// `if __name__ == "__main__":` block and is imported by another package. Such
// a block is a demo or a debug aid in library code. A __main__.py file still
// makes an entrypoint, and so does a guard in a package nothing imports
// or in one of commands, the packages the project declares as commands.
func dropImportedMainGuards(index Index, graph map[string][]string, commands map[string]bool) {
	imported := map[string]bool{}
	for from, targets := range graph {
		for _, to := range targets {
			if to != from {
				imported[to] = true
			}
		}
	}
	for path, ev := range index.Packages {
		if !ev.HasMain || !imported[path] || commands[path] || hasPythonMainFile(ev.Files) {
			continue
		}
		ev.HasMain = false
		ev.DeliveryHint = scriptDeliveryHint(ev)
		index.Packages[path] = ev
	}
}

// pythonCommandPackages finds the packages that hold a module some
// pyproject.toml in the repository declares as a command.
func pythonCommandPackages(roots []pyrepo.Root, names pythonNameScopes, modules map[string]map[string]struct{}) map[string]bool {
	out := map[string]bool{}
	for _, root := range roots {
		for _, mod := range pyrepo.ScriptModules(root.Dir) {
			scope := names.fromDir(root.Dir, mod)
			if path, ok := scope.lookup(mod); ok {
				out[path] = true
				continue
			}
			i := strings.LastIndexByte(mod, '.')
			if i < 0 {
				continue
			}
			path, ok := scope.lookup(mod[:i])
			if !ok {
				continue
			}
			if _, isModule := modules[path][mod[i+1:]]; isModule {
				out[path] = true
			}
		}
	}
	return out
}

func hasPythonMainFile(files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool { return filepath.Base(f) == pythonMainFile })
}

// scriptDeliveryHint is the delivery hint of a Python or TypeScript package.
func scriptDeliveryHint(ev PackageEvidence) string {
	if ev.HasMain {
		return DeliveryCLI
	}
	if looksLikeHTTPServer(ev, false) {
		return DeliveryServerHTTP
	}
	if call, _ := judgeShape(ev); call == shapeYes {
		return DeliveryDTO
	}
	return ""
}

// pythonModuleStems returns the module names of a package's files, such as
// wiring for wiring.py, without __init__.
func pythonModuleStems(files []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		if stem != "__init__" {
			out[stem] = struct{}{}
		}
	}
	return out
}

type pythonPkg struct {
	RelPath string // repo-relative
	AbsDir  string
	Name    string // importable name (last path segment, or dotted under src/)
	Files   []string
}

func listPythonPackages(absRepo, projectRoot string) ([]pythonPkg, error) {
	searchRoots := []string{projectRoot}
	srcDir := filepath.Join(projectRoot, "src")
	if info, err := os.Stat(srcDir); err == nil && info.IsDir() {
		searchRoots = []string{srcDir}
	}

	ignored := gitignored.For(absRepo)
	var out []pythonPkg
	seen := map[string]struct{}{}
	for _, search := range searchRoots {
		err := filepath.WalkDir(search, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() {
				return nil
			}
			if path != search && ignored.Has(path) {
				return filepath.SkipDir
			}
			name := d.Name()
			switch name {
			case ".git", ".venv", "venv", "__pycache__", ".tox", "node_modules", "tests", "test", "testdata", ".eggs":
				if path != search {
					return filepath.SkipDir
				}
			}
			if strings.HasSuffix(name, ".egg-info") || strings.HasSuffix(name, ".dist-info") {
				return filepath.SkipDir
			}
			entries, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			var pyFiles []string
			hasInit := false
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				n := e.Name()
				if n == "__init__.py" {
					hasInit = true
				}
				if strings.HasSuffix(n, ".py") && !strings.HasPrefix(n, ".") && !isPythonTestFile(n) {
					pyFiles = append(pyFiles, n)
				}
			}
			if len(pyFiles) == 0 {
				return nil
			}
			// Package if __init__.py present, or directory under search with .py modules
			// that is not the search root itself (namespace / flat module dirs).
			if !hasInit && path == search {
				return nil
			}
			if !hasInit {
				// Only treat as package when it has multiple modules or is not a tests folder.
				if len(pyFiles) == 0 {
					return nil
				}
			}
			rel, err := filepath.Rel(absRepo, path)
			if err != nil {
				return terrors.Wrap(err, terrors.CodeInternal, "sourceindex.listPythonPackages", "rel").
					With("path", path)
			}
			relSlash := normalizePath(rel)
			if _, ok := seen[relSlash]; ok {
				return nil
			}
			seen[relSlash] = struct{}{}
			importName, err := pythonImportName(search, path)
			if err != nil {
				return err
			}
			sort.Strings(pyFiles)
			out = append(out, pythonPkg{
				RelPath: relSlash,
				AbsDir:  path,
				Name:    importName,
				Files:   pyFiles,
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

// pythonImportName is the dotted name code uses to import the package in
// dir: its path below the search root, which is the project root or the
// project's src folder. A search root that is itself a package takes its
// folder name.
func pythonImportName(search, dir string) (string, error) {
	rel, err := filepath.Rel(search, dir)
	if err != nil {
		return "", terrors.Wrap(err, terrors.CodeInternal, "sourceindex.pythonImportName", "rel").
			With("dir", dir)
	}
	if rel == "." {
		return filepath.Base(dir), nil
	}
	return strings.ReplaceAll(filepath.ToSlash(rel), "/", "."), nil
}

func scanPythonPackage(absRepo string, pkg pythonPkg) (PackageEvidence, []pythonImport, map[pyImportKey]*pyRawUse, error) {
	ev := PackageEvidence{
		Path:     pkg.RelPath,
		Name:     pkg.Name,
		Language: LangPython,
		Files:    make([]string, 0, len(pkg.Files)),
	}
	w := &pythonWalk{
		ev:              &ev,
		exportedDecls:   map[string]struct{}{},
		exportedFuncs:   map[string]struct{}{},
		exportedMethods: map[string]struct{}{},
		exportedVars:    map[string]struct{}{},
		typeAliases:     map[string]struct{}{},
		declCalls:       map[string]string{},
	}
	accessors := map[string]struct{}{}
	containerClasses := map[string]struct{}{}
	contract := contractTally{generators: map[string]struct{}{}}
	uses := map[pyImportKey]*pyRawUse{}

	for _, file := range pkg.Files {
		if file == pythonMainFile {
			// `python -m pkg` runs pkg/__main__.py, so the package is an
			// entrypoint even when the file has no __name__ guard and even when
			// it does not parse.
			ev.HasMain = true
		}
		abs := filepath.Join(pkg.AbsDir, file)
		rel, err := filepath.Rel(absRepo, abs)
		if err != nil {
			return PackageEvidence{}, nil, nil, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.scanPythonPackage", "rel file").
				With("file", abs)
		}
		ev.Files = append(ev.Files, normalizePath(rel))
		raw, err := os.ReadFile(abs)
		if err != nil {
			return PackageEvidence{}, nil, nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.scanPythonPackage", "read file").
				With("file", abs)
		}
		src := string(raw)
		contract.addGenerator(pythonContractGenerator(src))
		mod, err := parser2.ParseFile(abs, src)
		if err != nil || mod == nil {
			// Fail-closed on parse: keep the file in the inventory and count it,
			// because its declarations and imports are missing.
			ev.ParseFailures++
			continue
		}
		if doc := extractPythonDocstring(mod); doc != "" {
			if file == "__init__.py" || ev.PackageDoc == "" {
				ev.PackageDoc = doc
			}
		}
		w.src = src
		w.walk(mod.Body)
		collectPythonAccessors(mod.Body, accessors)
		collectPythonContainerClasses(mod.Body, containerClasses)
		collectPythonImportUses(mod, uses)
	}
	ev.ExportedDecls = sortedKeys(w.exportedDecls)
	ev.ExportedFuncs = sortedKeys(w.exportedFuncs)
	ev.ExportedMethods = sortedKeys(w.exportedMethods)
	if len(w.exportedVars) > 0 {
		ev.ExportedVars = sortedKeys(w.exportedVars)
	}
	values := map[string]struct{}{}
	for name := range w.exportedVars {
		if _, alias := w.typeAliases[name]; !alias {
			values[name] = struct{}{}
		}
	}
	if len(values) > 0 {
		ev.ValueDecls = sortedKeys(values)
	}
	if len(accessors) > 0 {
		ev.GlobalAccessors = sortedKeys(accessors)
	}
	if len(containerClasses) > 0 {
		ev.ContainerClasses = sortedKeys(containerClasses)
	}
	ev.ExportedBodies = w.bodies
	ev.GeneratedContract, ev.ContractGenerators = contract.result()
	if len(w.declCalls) > 0 {
		ev.DeclCalls = w.declCalls
	}
	// Serving code counts only in a package that imports a web framework, so
	// a decorator or call that merely shares a route name makes no server.
	if !ev.ImportsHTTPFramework {
		ev.HTTPFrameworkRoute = false
	}
	ev.DeliveryHint = scriptDeliveryHint(ev)
	return ev, w.imports, uses, nil
}

// pythonImport is one import a Python file makes, wherever the statement
// sits: at module level, inside a function, or in an if, try, with, loop or
// match block.
type pythonImport struct {
	// Module is the dotted module name. It is empty for `from . import x`.
	Module string
	// Level is the number of leading dots of a relative import, 0 when the
	// import is absolute.
	Level int
	// Names are the names `from m import a, b` brings in. Plain `import m`
	// has none.
	Names []string
	// TypeOnly marks an import under `if TYPE_CHECKING:`, which runs only
	// for the type checker.
	TypeOnly bool
}

// pythonMainFile is the file `python -m pkg` runs.
const pythonMainFile = "__main__.py"

// pythonClientSuffix marks a public class as a client constructor, such as
// Client or PaymentsClient.
const pythonClientSuffix = "Client"

// pythonWalk collects one package's evidence, exports and imports while it
// walks the statements of each parsed file.
type pythonWalk struct {
	src             string
	ev              *PackageEvidence
	exportedDecls   map[string]struct{}
	exportedFuncs   map[string]struct{}
	exportedMethods map[string]struct{}
	exportedVars    map[string]struct{}
	// typeAliases are the module-level assignments that name a type, such
	// as Provider = Callable[[Settings], Factory].
	typeAliases map[string]struct{}
	declCalls   map[string]string
	bodies      []SymbolBody
	imports     []pythonImport
	typeOnly    bool
	// depth counts the def and class statements around the current one. Only
	// statements at depth 0 export: module level, including the bodies of
	// module-level if, try, with and loop blocks.
	depth int
}

func (w *pythonWalk) walk(stmts []parser2.Stmt) {
	for _, st := range stmts {
		w.stmt(st)
	}
}

// nested walks the body of a def or class one level deeper, so nothing in it
// exports. Imports and evidence inside it still count.
func (w *pythonWalk) nested(stmts []parser2.Stmt) {
	w.depth++
	w.walk(stmts)
	w.depth--
}

func (w *pythonWalk) stmt(st parser2.Stmt) {
	switch n := st.(type) {
	case *parser2.Import:
		w.importStmt(n)
	case *parser2.ImportFrom:
		w.importFromStmt(n)
	case *parser2.FunctionDef:
		w.funcDef(n.Name, n.P, n.DecoratorList, n.Body)
	case *parser2.AsyncFunctionDef:
		w.funcDef(n.Name, n.P, n.DecoratorList, n.Body)
	case *parser2.ClassDef:
		w.classDef(n)
	case *parser2.If:
		w.ifStmt(n)
	case *parser2.Assign:
		inspectExpr(n.Value, w.ev)
		for _, t := range n.Targets {
			inspectExpr(t, w.ev)
			w.assign(t, n.Value, n.P)
		}
	case *parser2.ExprStmt:
		inspectExpr(n.Value, w.ev)
	case *parser2.AnnAssign:
		inspectExpr(n.Value, w.ev)
		inspectExpr(n.Annotation, w.ev)
		w.assign(n.Target, n.Value, n.P)
		if t, ok := n.Target.(*parser2.Name); ok && pyLastName(n.Annotation) == pyTypeAliasAnnotation {
			w.typeAliases[t.Id] = struct{}{}
		}
	case *parser2.TypeAlias:
		if n.Name != nil && w.depth == 0 && isPublicPythonName(n.Name.Id) {
			w.exportedDecls[n.Name.Id] = struct{}{}
			w.bodies = append(w.bodies, SymbolBody{Name: n.Name.Id, Kind: symbolBodyType, Source: snippetAround(w.src, n.P)})
		}
	default:
		for _, body := range nestedPythonBodies(st) {
			w.walk(body)
		}
	}
}

func (w *pythonWalk) importStmt(n *parser2.Import) {
	for _, a := range n.Names {
		markPythonImport(w.ev, a.Name)
		w.imports = append(w.imports, pythonImport{Module: strings.TrimSpace(a.Name), TypeOnly: w.typeOnly})
	}
}

func (w *pythonWalk) importFromStmt(n *parser2.ImportFrom) {
	mod := strings.TrimSpace(n.Module)
	if mod != "" {
		markPythonImport(w.ev, mod)
	}
	names := make([]string, 0, len(n.Names))
	for _, a := range n.Names {
		names = append(names, a.Name)
	}
	w.imports = append(w.imports, pythonImport{Module: mod, Level: n.Level, Names: names, TypeOnly: w.typeOnly})
}

// assign records a module-level binding such as `container = Injector()` or
// `timeout: int = 30` as a declaration. A tuple or list target binds each name
// in it. For a single name bound to a call, declCalls keeps the called name, so
// a later reader can tell an instance from a constant.
func (w *pythonWalk) assign(target, value parser2.Expr, p parser2.Pos) {
	if w.depth != 0 {
		return
	}
	switch t := target.(type) {
	case *parser2.Name:
		if !isPublicPythonName(t.Id) {
			return
		}
		if _, seen := w.exportedDecls[t.Id]; !seen {
			w.bodies = append(w.bodies, SymbolBody{Name: t.Id, Kind: symbolBodyValue, Source: snippetAround(w.src, p)})
		}
		w.exportedDecls[t.Id] = struct{}{}
		w.exportedVars[t.Id] = struct{}{}
		if isPyTypeAliasValue(value) {
			w.typeAliases[t.Id] = struct{}{}
		}
		if call, ok := value.(*parser2.Call); ok {
			if name := exprName(call.Func); name != "" {
				if _, seen := w.declCalls[t.Id]; !seen {
					w.declCalls[t.Id] = name
				}
			}
		}
	case *parser2.Tuple:
		for _, e := range t.Elts {
			w.assign(e, nil, p)
		}
	case *parser2.List:
		for _, e := range t.Elts {
			w.assign(e, nil, p)
		}
	case *parser2.Starred:
		w.assign(t.Value, nil, p)
	}
}

func (w *pythonWalk) funcDef(name string, p parser2.Pos, decorators []parser2.Expr, body []parser2.Stmt) {
	if w.depth == 0 && isPublicPythonName(name) {
		w.exportedFuncs[name] = struct{}{}
		w.bodies = append(w.bodies, SymbolBody{Name: name, Kind: symbolBodyFunc, Source: snippetAround(w.src, p)})
		collectRoleFuncName(name, w.ev)
	}
	inspectDecorators(decorators, w.ev)
	w.nested(body)
}

// classDef records a module-level class and its public methods. A class
// inside a def or another class exports nothing, though its bases and
// decorators still count as evidence.
func (w *pythonWalk) classDef(n *parser2.ClassDef) {
	ev := w.ev
	top := w.depth == 0
	if top && isPublicPythonName(n.Name) {
		w.exportedDecls[n.Name] = struct{}{}
		w.bodies = append(w.bodies, SymbolBody{Name: n.Name, Kind: symbolBodyType, Source: snippetAround(w.src, n.P)})
		if strings.HasSuffix(n.Name, pythonClientSuffix) {
			ev.ClientConstructor = true
		}
		if n.Name == "JobRunner" {
			ev.PipelineRunnerType = true
		}
		if n.Name == "ModuleRegistry" {
			ev.PipelineRegistryParam = true
		}
	}
	for _, base := range n.Bases {
		if nameLooksLike(base, "BaseModel", "TypedDict") {
			ev.JSONTags = true
		}
	}
	inspectDecorators(n.DecoratorList, ev)
	for _, d := range n.DecoratorList {
		if nameLooksLike(d, "dataclass") {
			ev.JSONTags = true
		}
	}
	if top {
		w.classMethods(n)
	}
	w.nested(n.Body)
}

// classMethods records the public methods of a module-level class and the
// job handler evidence their names give.
func (w *pythonWalk) classMethods(n *parser2.ClassDef) {
	ev := w.ev
	methods := map[string]bool{}
	for _, bodyStmt := range n.Body {
		var name string
		switch fn := bodyStmt.(type) {
		case *parser2.FunctionDef:
			name = fn.Name
		case *parser2.AsyncFunctionDef:
			name = fn.Name
		}
		if name != "" && isPublicPythonName(name) {
			w.exportedMethods[n.Name+"."+name] = struct{}{}
			methods[name] = true
			collectRoleName(name, ev)
		}
	}
	if methods["Kind"] && methods["Validate"] && methods["Run"] {
		ev.JobHandlerImpl = true
	}
	// Python often uses snake_case for the same trio.
	if methods["kind"] && methods["validate"] && methods["run"] {
		ev.JobHandlerImpl = true
	}
}

// ifStmt walks both branches. The body of `if TYPE_CHECKING:` (or
// `if typing.TYPE_CHECKING:`) marks its imports type-only; the else branch
// runs at import time, so it does not.
func (w *pythonWalk) ifStmt(n *parser2.If) {
	if isDunderMainGuard(n.Test) {
		w.ev.HasMain = true
	}
	outer := w.typeOnly
	w.typeOnly = outer || nameLooksLike(n.Test, "TYPE_CHECKING")
	w.walk(n.Body)
	w.typeOnly = outer
	w.walk(n.Orelse)
}

// nestedPythonBodies returns the statement lists inside a loop, with, try or
// match block, so the walk reaches imports and declarations in each.
func nestedPythonBodies(st parser2.Stmt) [][]parser2.Stmt {
	switch n := st.(type) {
	case *parser2.For:
		return [][]parser2.Stmt{n.Body, n.Orelse}
	case *parser2.AsyncFor:
		return [][]parser2.Stmt{n.Body, n.Orelse}
	case *parser2.While:
		return [][]parser2.Stmt{n.Body, n.Orelse}
	case *parser2.With:
		return [][]parser2.Stmt{n.Body}
	case *parser2.AsyncWith:
		return [][]parser2.Stmt{n.Body}
	case *parser2.Try:
		out := [][]parser2.Stmt{n.Body, n.Orelse, n.Finalbody}
		for _, h := range n.Handlers {
			if h != nil {
				out = append(out, h.Body)
			}
		}
		return out
	case *parser2.Match:
		out := make([][]parser2.Stmt, 0, len(n.Cases))
		for _, c := range n.Cases {
			if c != nil {
				out = append(out, c.Body)
			}
		}
		return out
	default:
		return nil
	}
}

// pythonRouteDecorators are decorators that register a route, such as
// @app.get or @blueprint.route. They count only with a web framework import.
var pythonRouteDecorators = []string{
	"get", "post", "put", "patch", "delete", "head", "options",
	"route", "api_route", "websocket", "api_view",
}

// pythonServingCalls build an app or router object, or register routes on
// one. They count only with a web framework import. Generic names such as
// add_route stay out: other libraries use them for their own graphs, and an
// aiohttp or Starlette server already shows through its constructor.
var pythonServingCalls = []string{
	"FastAPI", "APIRouter", "Flask", "Blueprint", "Starlette", "Application",
	"add_url_rule", "register_blueprint", "add_api_route", "add_api_websocket_route",
	"include_router",
}

func markPythonImport(ev *PackageEvidence, mod string) {
	mod = strings.TrimSpace(mod)
	if mod == "" {
		return
	}
	top := strings.Split(mod, ".")[0]
	switch top {
	case "fastapi", "flask", "starlette", "aiohttp", "django":
		// An import alone makes no server: a package that only reads
		// current_app or raises HTTPException imports the framework too.
		ev.ImportsHTTPFramework = true
	case "subprocess":
		ev.ImportsOsExec = true
	case "grpc", "grpcio":
		ev.ImportsGRPC = true
	case "opentelemetry":
		ev.ImportsOTel = true
	case "prometheus_client":
		ev.ImportsPrometheus = true
	case "pydantic":
		ev.JSONTags = true
	case "dataclasses":
		ev.JSONTags = true
	case "pytest", "unittest", "hypothesis":
		// Test files are never scanned, so this is a production file.
		ev.ImportsTestFramework = true
	case "celery", "rq", "arq":
		ev.ImportsJobFramework = true
	case "click", "typer", "argparse":
		ev.ImportsCLIFramework = true
		if top == "argparse" {
			ev.CLIFlagParse = true
		}
	case "neo4j", "meilisearch", "redis", "pymongo", "motor", "sqlalchemy", "asyncpg", "psycopg2", "psycopg":
		ev.ImportsExternalDriver = true
	case "typing_extensions", "typing":
		// TypedDict may appear; do not set alone
	}
}

func inspectDecorators(decorators []parser2.Expr, ev *PackageEvidence) {
	for _, d := range decorators {
		if nameLooksLike(d, pythonRouteDecorators...) {
			ev.HTTPFrameworkRoute = true
		}
		if nameLooksLike(d, "dataclass") {
			ev.JSONTags = true
		}
		if nameLooksLike(d, "task", "app.task", "shared_task", "job") {
			ev.JobTaskDecorator = true
			ev.ImportsJobFramework = true
		}
		if nameLooksLike(d, "click.command", "click.group", "command", "app.command", "typer.command") {
			ev.CLIDispatchExport = true
			ev.CLISubcommand = true
			ev.ImportsCLIFramework = true
		}
	}
}

func inspectExpr(expr parser2.Expr, ev *PackageEvidence) {
	switch n := expr.(type) {
	case *parser2.Call:
		if nameLooksLike(n.Func, pythonServingCalls...) {
			ev.HTTPFrameworkRoute = true
		}
		if nameLooksLike(n.Func, "delay", "apply_async", "enqueue", "enqueue_job") {
			ev.JobEnqueueExport = true
		}
		if nameLooksLike(n.Func, "ArgumentParser", "add_argument", "parse_args") {
			ev.CLIFlagParse = true
			ev.ImportsCLIFramework = true
		}
		if nameLooksLike(n.Func, "upsert_documents", "add_documents", "index_documents",
			"delete_documents", "delete_all_documents", "chunk_files") {
			ev.IngestIndexOps = true
		}
		if nameLooksLike(n.Func, "register", "register_module", "Register") {
			ev.PipelineRegisterExport = true
			ev.JobRegisterCall = true
		}
		if nameLooksLike(n.Func, "GraphDatabase", "AsyncGraphDatabase", "Meilisearch", "Redis", "MongoClient") {
			ev.ImportsExternalDriver = true
			ev.ClientConstructor = true
		}
		if nameLooksLike(n.Func, "run", "Popen", "call", "system") {
			// Only count as exec when subprocess already imported; soft signal via ImportsOsExec already set.
		}
		inspectExpr(n.Func, ev)
		for _, a := range n.Args {
			inspectExpr(a, ev)
		}
	case *parser2.Attribute:
		if n.Attr == "delay" || n.Attr == "apply_async" {
			ev.JobEnqueueExport = true
		}
		if n.Attr == "command" || n.Attr == "add_command" {
			ev.CLISubcommand = true
		}
		if n.Attr == "write" || n.Attr == "write_text" || n.Attr == "dump" {
			ev.ExportFileWrite = true
		}
		inspectExpr(n.Value, ev)
	case *parser2.Name:
		if n.Id == "TypedDict" {
			ev.JSONTags = true
		}
	}
}

func isDunderMainGuard(test parser2.Expr) bool {
	// __name__ == "__main__"
	cmp, ok := test.(*parser2.Compare)
	if !ok || len(cmp.Ops) != 1 || len(cmp.Comparators) != 1 {
		return false
	}
	if cmp.Ops[0] != "Eq" && cmp.Ops[0] != "==" {
		// gopapy may use Eq as op name
		if !strings.EqualFold(cmp.Ops[0], "Eq") && cmp.Ops[0] != "==" {
			return false
		}
	}
	left, ok := cmp.Left.(*parser2.Name)
	if !ok || left.Id != "__name__" {
		return false
	}
	right, ok := cmp.Comparators[0].(*parser2.Constant)
	if !ok {
		return false
	}
	s, ok := right.Value.(string)
	return ok && s == "__main__"
}

// collectRoleFuncName records the role evidence a function name gives,
// config loaders and locator names included.
func collectRoleFuncName(name string, ev *PackageEvidence) {
	collectRoleName(name, ev)
	if isConfigLoaderName(name) {
		ev.ConfigSurface = true
	}
	if isLocatorName(name) {
		ev.LocatorSurface = true
	}
}

// isConfigLoaderName reports a load, load_config or load_* name.
func isConfigLoaderName(name string) bool {
	return name == "load" || name == "load_config" || strings.HasPrefix(name, "load_")
}

// isLocatorName reports a name that finds or maps a path, such as find_root
// or pii_to_enc.
func isLocatorName(name string) bool {
	switch name {
	case "find", "resolve", "root", "content_root", "static_dir", "instance_root", "is_process_extract", "is_under_pii":
		return true
	}
	for _, prefix := range []string{"find_", "pii_", "enc_", "normalize_", "prefix_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// collectRoleName records the role evidence a name gives, except config
// loaders and locator names. A Python method named load or find works on its
// own object, such as a model read from a file or a row in a table, so only
// module-level functions with those names mark a config or locator package.
func collectRoleName(name string, ev *PackageEvidence) {
	switch name {
	case "enqueue", "submit", "delay":
		ev.JobEnqueueExport = true
	case "register":
		ev.JobRegisterExport = true
	case "run", "run_loop", "worker_main":
		ev.JobRunLoop = true
	case "run_cli", "main", "cli":
		ev.CLIDispatchExport = true
	case "sync":
		ev.IngestSyncExport = true
	case "watch", "watch_pii":
		ev.IngestWatch = true
	case "build", "render":
		ev.ViewBuildExport = true
	case "validate", "validate_all", "validate_refs", "validate_file", "validate_product":
		ev.ValidationSurface = true
	case "write_payload":
		ev.ExportSurface = true
	}
	if strings.HasPrefix(name, "export_") || strings.HasPrefix(name, "marshal_") {
		ev.ExportSurface = true
	}
	if strings.HasPrefix(name, "validate_") {
		ev.ValidationSurface = true
	}
	if strings.HasPrefix(name, "register_") || strings.HasPrefix(name, "Register") {
		ev.PipelineRegisterExport = true
	}
	if name == "new_modules" || strings.HasPrefix(name, "new_") && strings.HasSuffix(name, "_modules") {
		ev.PipelineModuleMap = true
	}
}

func nameLooksLike(expr parser2.Expr, names ...string) bool {
	got := exprName(expr)
	for _, want := range names {
		if got == want || strings.HasSuffix(got, "."+want) {
			return true
		}
	}
	return false
}

func exprName(expr parser2.Expr) string {
	switch n := expr.(type) {
	case *parser2.Name:
		return n.Id
	case *parser2.Attribute:
		base := exprName(n.Value)
		if base == "" {
			return n.Attr
		}
		return base + "." + n.Attr
	case *parser2.Call:
		return exprName(n.Func)
	default:
		return ""
	}
}

func isPublicPythonName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, "_") {
		return false
	}
	r, _ := utf8First(name)
	return unicode.IsLetter(r)
}

func utf8First(s string) (rune, int) {
	for _, r := range s {
		return r, 1
	}
	return 0, 0
}

func snippetAround(src string, p parser2.Pos) string {
	lines := strings.Split(src, "\n")
	if p.Line <= 0 || p.Line > len(lines) {
		if len(src) > 400 {
			return src[:400]
		}
		return src
	}
	start := p.Line - 1
	end := start + 12
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[start:end], "\n")
}

// pythonPackageNames maps import names to first-party package paths.
type pythonPackageNames struct {
	// byName holds each package's full dotted name.
	byName map[string]string
	// byFirst holds the shortest package path under each first segment. It
	// stands in for a top-level namespace folder that is not a package.
	byFirst map[string]string
	// regular holds the first segments whose folder has an __init__.py. Python
	// reads such a package from one place only, so no other project adds to it.
	regular map[string]struct{}
	// wider is asked for a name this table does not hold, or is nil.
	wider *pythonPackageNames
}

func newPythonPackageNames() pythonPackageNames {
	return pythonPackageNames{
		byName:  map[string]string{},
		byFirst: map[string]string{},
		regular: map[string]struct{}{},
	}
}

// pythonNameScopes keeps the package names of each project in a repository
// apart, because two projects can each have a package with the same name.
type pythonNameScopes struct {
	all    pythonPackageNames            // every project's names; a later project wins
	byRoot map[string]pythonPackageNames // project folder -> its own names
	rootOf map[string]string             // package path -> project folder
}

func newPythonNameScopes() pythonNameScopes {
	return pythonNameScopes{
		all:    newPythonPackageNames(),
		byRoot: map[string]pythonPackageNames{},
		rootOf: map[string]string{},
	}
}

func (s pythonNameScopes) add(root string, pkg pythonPkg, path string) {
	own, ok := s.byRoot[root]
	if !ok {
		own = newPythonPackageNames()
		s.byRoot[root] = own
	}
	own.add(pkg.Name, path)
	s.all.add(pkg.Name, path)
	if !strings.Contains(pkg.Name, ".") && slices.Contains(pkg.Files, "__init__.py") {
		own.regular[pkg.Name] = struct{}{}
	}
	s.rootOf[path] = root
}

// forImport returns the names to look mod up in when the package at path
// imports it: those of the package's own project when it has the top-level
// name, then of each project folder around it, and last of every project. A
// namespace package can be spread over projects, so its other parts are still
// found.
func (s pythonNameScopes) forImport(path, mod string) pythonPackageNames {
	return s.fromDir(s.rootOf[path], mod)
}

// fromDir returns the names to look mod up in from a project folder.
func (s pythonNameScopes) fromDir(dir, mod string) pythonPackageNames {
	first, _, _ := strings.Cut(mod, ".")
	for dir != "" {
		if own, ok := s.byRoot[dir]; ok {
			if _, has := own.byFirst[first]; has {
				if _, regular := own.regular[first]; !regular {
					own.wider = &s.all
				}
				return own
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return s.all
}

// lookup finds the package with exactly this dotted name.
func (n pythonPackageNames) lookup(name string) (string, bool) {
	if target, ok := n.byName[name]; ok {
		return target, true
	}
	if n.wider != nil {
		return n.wider.lookup(name)
	}
	return "", false
}

func (n pythonPackageNames) add(name, path string) {
	if name == "" {
		return
	}
	n.byName[name] = path
	first := strings.Split(name, ".")[0]
	if prev, ok := n.byFirst[first]; !ok || len(path) < len(prev) {
		n.byFirst[first] = path
	}
}

// collectPythonImportGraph builds first-party edges from the imports each
// package's scan recorded, keyed by package path. It also returns, per
// package, the relative imports that climb above the top-level package and
// so get no edge.
func collectPythonImportGraph(index Index, imports map[string][]pythonImport, names pythonNameScopes) (map[string][]string, map[string]int) {
	graph := map[string][]string{}
	unresolved := map[string]int{}
	for path, list := range imports {
		pkg := index.Packages[path].Name
		seen := map[string]struct{}{}
		var targets []string
		for _, imp := range list {
			abs, ok := absolutePythonImport(pkg, imp)
			if !ok {
				unresolved[path]++
				continue
			}
			for _, target := range names.forImport(path, abs.Module).resolve(abs) {
				if target == path {
					continue
				}
				if _, dup := seen[target]; dup {
					continue
				}
				seen[target] = struct{}{}
				targets = append(targets, target)
			}
		}
		if len(targets) > 0 {
			sort.Strings(targets)
			graph[path] = targets
		}
	}
	return graph, unresolved
}

// absolutePythonImport turns a relative import made in package pkg into an
// absolute one. One dot means pkg itself and each further dot one package
// up, so `from ..container import x` in shop.orders reads shop.container.
// It reports false when the dots climb above the top-level package.
func absolutePythonImport(pkg string, imp pythonImport) (pythonImport, bool) {
	if imp.Level == 0 {
		return imp, true
	}
	parts := strings.Split(pkg, ".")
	up := imp.Level - 1
	if pkg == "" || up >= len(parts) {
		return pythonImport{}, false
	}
	base := strings.Join(parts[:len(parts)-up], ".")
	abs := imp
	abs.Level = 0
	abs.Module = base
	if imp.Module != "" {
		abs.Module = base + "." + imp.Module
	}
	return abs, true
}

// resolve finds the first-party packages an absolute import lands on.
// `from shop import orders` lands on the shop.orders package when one
// exists, and on shop otherwise.
func (n pythonPackageNames) resolve(imp pythonImport) []string {
	if imp.Module == "" {
		return nil
	}
	var out []string
	for _, name := range imp.Names {
		if target, ok := n.lookup(imp.Module + "." + name); ok {
			out = append(out, target)
		}
	}
	if len(out) > 0 {
		return out
	}
	if target, ok := n.longestPrefix(imp.Module); ok {
		return []string{target}
	}
	return nil
}

// longestPrefix finds the package for the full dotted name, then for each
// shorter prefix in turn, and last for the first segment, so
// shop.container.build lands on shop.container when no build package exists.
func (n pythonPackageNames) longestPrefix(mod string) (string, bool) {
	for name := mod; name != ""; {
		if target, ok := n.lookup(name); ok {
			return target, true
		}
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			break
		}
		name = name[:i]
	}
	target, ok := n.byFirst[strings.Split(mod, ".")[0]]
	return target, ok
}

func extractPythonDocstring(mod *parser2.Module) string {
	if mod == nil || len(mod.Body) == 0 {
		return ""
	}
	exprStmt, ok := mod.Body[0].(*parser2.ExprStmt)
	if !ok {
		return ""
	}
	constExpr, ok := exprStmt.Value.(*parser2.Constant)
	if !ok {
		return ""
	}
	str, ok := constExpr.Value.(string)
	if !ok {
		return ""
	}
	return compactPackageDoc(str)
}
