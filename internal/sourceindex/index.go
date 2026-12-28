package sourceindex

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/behaviorengineering/typology/internal/gitignored"
	"github.com/behaviorengineering/typology/internal/gorepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// Delivery hint values for fail-closed package classification.
const (
	DeliveryCLI        = "cli"
	DeliveryServerHTTP = "server-http"
	DeliveryServerUI   = "server-ui"
	DeliveryServerGRPC = "server-grpc"
	DeliveryDTO        = "dto"
)

// SymbolBody is one AST-extracted source fragment for RLM progressive context.
type SymbolBody struct {
	Name   string `json:"name" yaml:"name"`
	Kind   string `json:"kind" yaml:"kind"` // type, func, method, value, error
	Source string `json:"source" yaml:"source"`
}

// SymbolBody kinds the Python reader writes.
const (
	symbolBodyFunc  = "func"
	symbolBodyType  = "type"
	symbolBodyValue = "value"
)

// PackageEvidence summarizes static source evidence for one package.
type PackageEvidence struct {
	Path            string   `json:"path"`
	Name            string   `json:"name"`
	Language        string   `json:"language,omitempty"` // go|python|typescript
	Files           []string `json:"files,omitempty"`
	PackageDoc      string   `json:"packageDoc,omitempty"`
	ExportedDecls   []string `json:"exportedDecls,omitempty"`
	ExportedFuncs   []string `json:"exportedFuncs,omitempty"`
	ExportedMethods []string `json:"exportedMethods,omitempty"`
	// DeclCalls maps a module-level name in ExportedDecls to the name its
	// value calls, such as container to Injector. A name bound to a literal
	// or to another name has no entry. Only the Python reader fills it.
	DeclCalls           map[string]string `json:"declCalls,omitempty"`
	UnexportedDecls     []string          `json:"unexportedDecls,omitempty"`
	UnexportedFuncs     []string          `json:"unexportedFuncs,omitempty"`
	UnexportedMethods   []string          `json:"unexportedMethods,omitempty"`
	ErrorTypes          []string          `json:"errorTypes,omitempty"`
	ExportedBodies      []SymbolBody      `json:"exportedBodies,omitempty"`
	PrivateOneHopBodies []SymbolBody      `json:"privateOneHopBodies,omitempty"`
	HasMain             bool              `json:"hasMain,omitempty"`
	JSONTags            bool              `json:"jsonTags,omitempty"` // Go tags or Python typed fields
	// WorkSigns are what a Go package's function bodies do beyond handling
	// data: start a goroutine, use a channel, take a context, or call a
	// package outside goPurePackages.
	WorkSigns []string `json:"workSigns,omitempty"`
	// ServerSigns are what a Go package's bodies do to receive requests, or
	// nil when they were not read.
	ServerSigns *ServerSigns `json:"serverSigns,omitempty"`
	// AdapterSigns are what a Go package's bodies do to reach another system,
	// or nil when they were not read.
	AdapterSigns *AdapterSigns `json:"adapterSigns,omitempty"`
	// CommandSigns are what a Go package's bodies do to define or run commands,
	// nil when they were not read.
	CommandSigns *CommandSigns `json:"commandSigns,omitempty"`
	// DefaultExportsBehaviour marks a TypeScript package with a file whose
	// default export is a function, a class or a component.
	DefaultExportsBehaviour bool `json:"defaultExportsBehaviour,omitempty"`
	GoEmbed                 bool `json:"goEmbed,omitempty"`
	EmbedsStatic            bool `json:"embedsStatic,omitempty"`
	ImportsNetHTTP          bool `json:"importsNetHTTP,omitempty"`
	ImportsOsExec           bool `json:"importsOsExec,omitempty"`
	ImportsGRPC             bool `json:"importsGrpc,omitempty"`
	ImportsOTel             bool `json:"importsOtel,omitempty"`
	ImportsPrometheus       bool `json:"importsPrometheus,omitempty"`
	HTTPSurfaceIdent        bool `json:"httpSurfaceIdent,omitempty"`
	// Mechanical HTTP serving signals (production .go only; never from _test.go).
	HTTPMuxParam         bool `json:"httpMuxParam,omitempty"`         // exported func takes *http.ServeMux
	HTTPRouteRegister    bool `json:"httpRouteRegister,omitempty"`    // Handle / HandleFunc registration
	HTTPListenServe      bool `json:"httpListenServe,omitempty"`      // ListenAndServe / Serve*
	HTTPHandlerSignature bool `json:"httpHandlerSignature,omitempty"` // exported (ResponseWriter, *Request)
	HTTPHandlerResult    bool `json:"httpHandlerResult,omitempty"`    // returns http.Handler / HandlerFunc
	HTTPFileServer       bool `json:"httpFileServer,omitempty"`       // http.FileServer
	HTTPResponseHelper   bool `json:"httpResponseHelper,omitempty"`   // http.Error / Status* corroboration
	ImportsHTTPFramework bool `json:"importsHttpFramework,omitempty"` // gin/echo/chi/mux/fiber/…
	HTTPFrameworkRoute   bool `json:"httpFrameworkRoute,omitempty"`   // framework route registration call
	GRPCServerIdent      bool `json:"grpcServerIdent,omitempty"`
	// SkippedFolderImports counts TypeScript imports that point into a folder
	// the reader skips (generated, dist, node_modules and the rest of
	// tsrepo.SkipDir). They get no edge.
	SkippedFolderImports int `json:"skippedFolderImports,omitempty"`
	// UnresolvedAliasImports counts TypeScript imports that look like an
	// alias (a tsconfig paths pattern matched, or the import starts with @/,
	// ~/, ~ or #) but resolve to no file in the repository. They get no edge.
	UnresolvedAliasImports int `json:"unresolvedAliasImports,omitempty"`
	// UnresolvedRelativeImports counts relative imports that get no edge.
	// In TypeScript the target and its folder do not exist, such as an
	// uncommitted codegen folder, so the import gets no edge rather than one
	// to the nearest package above the path. In Python the leading dots
	// climb above the top-level package.
	UnresolvedRelativeImports int `json:"unresolvedRelativeImports,omitempty"`
	// ParseFailures counts Python and TypeScript files the parser rejected.
	// They stay in Files, but their declarations and imports are missing.
	ParseFailures int `json:"parseFailures,omitempty"`
	// Worker / queue / CLI / ingest (language-neutral; finders fill these).
	JobHandlerImpl      bool `json:"jobHandlerImpl,omitempty"`      // Kind+Validate+Run on one concrete type
	JobRegisterExport   bool `json:"jobRegisterExport,omitempty"`   // exported Register
	JobRegisterCall     bool `json:"jobRegisterCall,omitempty"`     // Register(...) / registerHandler(...)
	JobEnqueueExport    bool `json:"jobEnqueueExport,omitempty"`    // Enqueue / Submit / Delay / apply_async
	JobRunLoop          bool `json:"jobRunLoop,omitempty"`          // Run / RunLoop with context
	JobTaskDecorator    bool `json:"jobTaskDecorator,omitempty"`    // @task / @app.task (Python)
	ValidationSurface   bool `json:"validationSurface,omitempty"`   // validate / validate_*
	ConfigSurface       bool `json:"configSurface,omitempty"`       // load / load_config / load_* (not Python methods)
	LocatorSurface      bool `json:"locatorSurface,omitempty"`      // find_root / pii_to_enc / prefix_match (Python functions, not methods)
	ImportsJobFramework bool `json:"importsJobFramework,omitempty"` // celery / rq / arq
	CLIDispatchExport   bool `json:"cliDispatchExport,omitempty"`   // RunCLI / Execute / Run(args, writers)
	CLIFlagParse        bool `json:"cliFlagParse,omitempty"`        // flag.Parse / cobra / argparse
	CLISubcommand       bool `json:"cliSubcommand,omitempty"`       // string-case subcommand switch
	ImportsCLIFramework bool `json:"importsCliFramework,omitempty"` // click / typer / argparse
	IngestSyncExport    bool `json:"ingestSyncExport,omitempty"`    // Sync(ctx, ...)
	IngestIndexOps      bool `json:"ingestIndexOps,omitempty"`      // upsert / delete / chunk index ops
	IngestWatch         bool `json:"ingestWatch,omitempty"`         // Watch / poll loop
	// Adapter / pipeline / view (language-neutral).
	ClientConstructor      bool   `json:"clientConstructor,omitempty"`      // New returns *Client
	ImportsExternalDriver  bool   `json:"importsExternalDriver,omitempty"`  // neo4j / meili / redis / …
	PipelineRegistryParam  bool   `json:"pipelineRegistryParam,omitempty"`  // *ModuleRegistry param
	PipelineRegisterExport bool   `json:"pipelineRegisterExport,omitempty"` // Register* modules
	PipelineModuleMap      bool   `json:"pipelineModuleMap,omitempty"`      // map[string]Module result
	PipelineRunnerType     bool   `json:"pipelineRunnerType,omitempty"`     // JobRunner / NewJobRunner
	ViewBuildExport        bool   `json:"viewBuildExport,omitempty"`        // Build/Render -> local Page
	ExportSurface          bool   `json:"exportSurface,omitempty"`          // Export*/Marshal* exports
	ExportFileWrite        bool   `json:"exportFileWrite,omitempty"`        // file writes (os.WriteFile/Create)
	DeliveryHint           string `json:"deliveryHint,omitempty"`
	// GeneratedContract marks generated API code: at least half of the
	// production files carry the "Code generated ... DO NOT EDIT." header
	// naming an API contract generator (protoc, go-swagger, oapi-codegen, ...).
	GeneratedContract  bool     `json:"generatedContract,omitempty"`
	ContractGenerators []string `json:"contractGenerators,omitempty"`
	// ConstructorReturnsInterface marks an exported New* function that returns
	// an interface declared in the same package: the package holds behaviour.
	ConstructorReturnsInterface bool `json:"constructorReturnsInterface,omitempty"`
	// ImportsTestFramework marks a production file importing testing, testify,
	// ginkgo, gomega or gomock: evidence the package exists to support tests.
	ImportsTestFramework bool `json:"importsTestFramework,omitempty"`
	// TelemetryServesOnly marks a package whose registered handlers all come
	// from a telemetry or profiling library (promhttp, echoprometheus, pprof,
	// expvar).
	TelemetryServesOnly bool `json:"telemetryServesOnly,omitempty"`
	// TelemetryWrapsOnly marks a package that calls otelhttp.NewHandler or
	// NewTransport, registers no other handler, and whose every ServeHTTP
	// method hands the request to a handler field.
	TelemetryWrapsOnly bool `json:"telemetryWrapsOnly,omitempty"`
	// HoldsDIContainer marks a package that creates a DI framework container
	// (dig, fx or do) and keeps it in a package-level variable or a field.
	HoldsDIContainer bool `json:"holdsDIContainer,omitempty"`
	// ServiceBagTypes are exported container-named structs whose fields hold
	// types from three or more other first-party packages.
	ServiceBagTypes []string `json:"serviceBagTypes,omitempty"`
	// serviceBagImports maps each exported container-named struct to the
	// import paths its fields hold types from, before the first-party filter.
	serviceBagImports map[string][]string
	// ImportUses maps each first-party package this one imports, by
	// repository path, to the names it uses from it. Go, Python and
	// TypeScript.
	ImportUses map[string]ImportUse `json:"importUses,omitempty"`
	// GlobalAccessors are exported functions whose body returns a
	// package-level variable, such as Default returning std. In TypeScript
	// and Python the variable is a module-level one of the same file, such
	// as getContainer returning container. Go, Python and TypeScript.
	GlobalAccessors []string `json:"globalAccessors,omitempty"`
	// ExportedVars are the exported module-level variables of a TypeScript
	// or Python package that aren't functions or classes, such as container
	// in export const container = new Container() or container = Runtime().
	ExportedVars []string `json:"exportedVars,omitempty"`
	// ValueDecls are the ExportedDecls that hold a value rather than declare
	// a type: Go vars and consts, and Python module-level assignments other
	// than type aliases, such as logger or MAX_RETRIES. The shape rule
	// doesn't count them, because they say nothing about whether a package
	// holds data or behaviour. Go and Python.
	ValueDecls []string `json:"valueDecls,omitempty"`
	// FrameworkUses maps each dependency injection framework this package
	// imports to the names it uses from it: fx, dig or wire by import path
	// in Go, @nestjs, inversify or tsyringe in TypeScript, where @nestjs
	// stands for @nestjs/core and @nestjs/common together, and
	// dependency_injector, injector, punq, lagom, fastapi or flask by
	// top-level module in Python.
	FrameworkUses map[string]ImportUse `json:"frameworkUses,omitempty"`
	// ContainerClasses are the public classes of a Python package that
	// subclass a dependency-injector container, such as Container in
	// class Container(containers.DeclarativeContainer).
	ContainerClasses []string `json:"containerClasses,omitempty"`
	// NestModuleWiring marks a TypeScript package with a NestJS @Module
	// decorator whose options list providers or imports.
	NestModuleWiring bool `json:"nestModuleWiring,omitempty"`
	// importUses holds the parsed files until the index build knows every
	// first-party package's name.
	importUses *importUseShapes
}

// HasStaticAnchor reports whether the package has at least one exported symbol
// or a main entrypoint that can act as a deterministic source anchor.
func (p PackageEvidence) HasStaticAnchor() bool {
	return p.HasMain || len(p.ExportedDecls) > 0 || len(p.ExportedFuncs) > 0 || len(p.ExportedMethods) > 0
}

// Index is a source evidence map keyed by normalized package path.
type Index struct {
	Packages map[string]PackageEvidence `json:"packages"`
}

// Build scans the repo and indexes local Go packages using go list plus AST.
func Build(repoRoot string) (Index, error) {
	repo := strings.TrimSpace(repoRoot)
	if repo == "" {
		return Index{}, terrors.New(terrors.CodeInvalid, "sourceindex.Build", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Index{}, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.Build", "abs repo").
			With("repo", repo)
	}
	modules, err := gorepo.ResolveModules(absRepo, nil, "")
	if err != nil {
		return Index{}, err
	}
	return BuildInModules(absRepo, modules)
}

// BuildInModules scans only the selected Go modules for source evidence.
func BuildInModules(repoRoot string, modules []gorepo.Module) (Index, error) {
	return buildInModules(repoRoot, modules, newASTGoReader)
}

// buildInModules reads each package's files with a reader of its own.
func buildInModules(repoRoot string, modules []gorepo.Module, newReader func() goFileReader) (Index, error) {
	repo := strings.TrimSpace(repoRoot)
	if repo == "" {
		return Index{}, terrors.New(terrors.CodeInvalid, "sourceindex.BuildInModules", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Index{}, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.BuildInModules", "abs repo").
			With("repo", repo)
	}
	if resolved, err := filepath.EvalSymlinks(absRepo); err == nil {
		absRepo = resolved
	}
	pkgs, err := listPackagesInModules(modules)
	if err != nil {
		return Index{}, err
	}
	modulePaths := make([]string, 0, len(modules))
	for _, mod := range modules {
		if path := strings.TrimSpace(mod.Path); path != "" {
			modulePaths = append(modulePaths, path)
		}
	}
	rels := make([]string, len(pkgs))
	names := make(map[string]string, len(pkgs))     // import path -> package name
	repoPaths := make(map[string]string, len(pkgs)) // import path -> repository path
	for i, pkg := range pkgs {
		rel, err := packageRel(absRepo, pkg.Dir)
		if err != nil {
			return Index{}, err
		}
		rels[i] = rel
		if pkg.ImportPath != "" {
			names[pkg.ImportPath] = pkg.Name
			repoPaths[pkg.ImportPath] = rel
		}
	}
	index := Index{Packages: make(map[string]PackageEvidence, len(pkgs))}
	useNames := withFrameworkNames(names)
	for i, pkg := range pkgs {
		ev, err := scanPackage(absRepo, pkg, newReader())
		if err != nil {
			return Index{}, err
		}
		ev.ServiceBagTypes = firstPartyServiceBags(ev.serviceBagImports, modulePaths)
		uses := ev.importUses.result(useNames)
		ev.ImportUses = resolveImportUses(uses, repoPaths)
		ev.FrameworkUses = frameworkUses(uses, repoPaths)
		ev.importUses = nil
		ev.Path = rels[i]
		index.Packages[rels[i]] = ev
	}
	return index, nil
}

// packageRel returns a package folder's normalized path relative to absRepo.
func packageRel(absRepo, dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", terrors.Wrap(err, terrors.CodeInternal, "sourceindex.Build", "abs package dir").
			With("dir", dir)
	}
	if resolved, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = resolved
	}
	rel, err := filepath.Rel(absRepo, absDir)
	if err != nil {
		return "", terrors.Wrap(err, terrors.CodeInternal, "sourceindex.Build", "rel package dir").
			With("dir", absDir)
	}
	return normalizePath(rel), nil
}

// Package returns the evidence for a normalized or relative package path.
func (i Index) Package(path string) (PackageEvidence, bool) {
	if len(i.Packages) == 0 {
		return PackageEvidence{}, false
	}
	want := normalizePath(path)
	if ev, ok := i.Packages[want]; ok {
		return ev, true
	}
	for key, ev := range i.Packages {
		key = normalizePath(key)
		if key == want || strings.HasSuffix(key, "/"+want) {
			return ev, true
		}
	}
	return PackageEvidence{}, false
}

// HasPackage reports whether the package path exists in the index.
func (i Index) HasPackage(path string) bool {
	_, ok := i.Package(path)
	return ok
}

// AnchoredPackages returns the number of packages with static anchors.
func (i Index) AnchoredPackages() int {
	count := 0
	for _, ev := range i.Packages {
		if ev.HasStaticAnchor() {
			count++
		}
	}
	return count
}

type listPackage struct {
	Dir             string   `json:"Dir"`
	ImportPath      string   `json:"ImportPath"`
	Name            string   `json:"Name"`
	GoFiles         []string `json:"GoFiles"`
	CompiledGoFiles []string `json:"CompiledGoFiles"`
	IgnoredGoFiles  []string `json:"IgnoredGoFiles"`
	Incomplete      bool     `json:"Incomplete"`
	Error           *struct {
		Err string `json:"Err"`
	} `json:"Error"`
}

func listPackagesInModules(modules []gorepo.Module) ([]listPackage, error) {
	var all []listPackage
	for _, mod := range modules {
		pkgs, err := listPackagesInModule(mod.Dir)
		if err != nil {
			return nil, err
		}
		all = append(all, pkgs...)
	}
	return all, nil
}

func listPackagesInModule(moduleRoot string) ([]listPackage, error) {
	// -e keeps harvest going when GOWORK=off surfaces missing go.sum noise;
	// incomplete packages are skipped below.
	cmd := exec.Command("go", "list", "-e", "-json", "./...")
	cmd.Dir = moduleRoot
	// Isolate each module from an enclosing workspace so sibling modules stay out of scope.
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.listPackages", "go list failed").
				With("stderr", strings.TrimSpace(string(ee.Stderr))).
				With("dir", moduleRoot)
		}
		return nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.listPackages", "go list").
			With("dir", moduleRoot)
	}
	// A package in a folder git ignores stays out, as in the Python and
	// TypeScript scans. The module root itself is never ignored.
	ignored := gitignored.For(moduleRoot)
	dec := json.NewDecoder(bytes.NewReader(out))
	var pkgs []listPackage
	for {
		var pkg listPackage
		if err := dec.Decode(&pkg); err != nil {
			if err == io.EOF {
				break
			}
			return nil, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.listPackages", "decode go list json").
				With("dir", moduleRoot)
		}
		if strings.TrimSpace(pkg.Dir) == "" || pkg.Error != nil || ignored.Has(pkg.Dir) {
			continue
		}
		pkgs = append(pkgs, pkg)
	}
	if len(pkgs) == 0 {
		return nil, terrors.New(terrors.CodeFailedPrecondition, "sourceindex.listPackages",
			"go list returned no usable packages").With("dir", moduleRoot)
	}
	return pkgs, nil
}

// packageFiles returns the files go list builds on this machine, plus the
// files another platform builds, so a package's _windows.go or
// //go:build linux files count as evidence wherever typology runs.
func packageFiles(absDir string, pkg listPackage) ([]string, error) {
	base := pkg.GoFiles
	if len(base) == 0 {
		base = pkg.CompiledGoFiles
	}
	variants, err := gorepo.PlatformVariants(absDir, pkg.IgnoredGoFiles)
	if err != nil {
		return nil, err
	}
	if len(variants) == 0 {
		return base, nil
	}
	files := append([]string(nil), base...)
	for _, v := range variants {
		files = append(files, v.Name)
	}
	sort.Strings(files)
	return files, nil
}

const maxSymbolBodyBytes = 4000

func truncateBody(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxSymbolBodyBytes {
		return s
	}
	return s[:maxSymbolBodyBytes] + "\n// ... truncated"
}

func nodeSource(fset *token.FileSet, src []byte, node ast.Node) string {
	if node == nil {
		return ""
	}
	start := fset.Position(node.Pos()).Offset
	end := fset.Position(node.End()).Offset
	if start < 0 || end > len(src) || start >= end {
		return ""
	}
	return string(src[start:end])
}

func typeSpecSource(fset *token.FileSet, src []byte, decl *ast.GenDecl, spec *ast.TypeSpec) string {
	if decl != nil && len(decl.Specs) == 1 {
		return nodeSource(fset, src, decl)
	}
	return nodeSource(fset, src, spec)
}

func oneHopPrivateBodies(exported []SymbolBody, private map[string]SymbolBody) []SymbolBody {
	needed := map[string]struct{}{}
	for _, b := range exported {
		for name := range private {
			base := name
			if i := strings.LastIndex(name, "."); i >= 0 {
				base = name[i+1:]
			}
			if strings.Contains(b.Source, base) {
				needed[name] = struct{}{}
			}
		}
	}
	out := make([]SymbolBody, 0, len(needed))
	for name := range needed {
		out = append(out, private[name])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func deliveryHint(ev PackageEvidence, httpSurfaceIdent bool) string {
	if ev.HasMain {
		return DeliveryCLI
	}
	if ev.GoEmbed && ev.EmbedsStatic {
		return DeliveryServerUI
	}
	if ev.EmbedsStatic || looksLikeHTTPServer(ev, httpSurfaceIdent) {
		return DeliveryServerHTTP
	}
	if ev.ImportsGRPC && ev.GRPCServerIdent {
		return DeliveryServerGRPC
	}
	if call, _ := judgeShape(ev); call == shapeYes {
		return DeliveryDTO
	}
	return ""
}

// looksLikeHTTPServer reports AST-verified HTTP serving (stdlib or router frameworks).
// Folder/path names are never evidence. Test files must not contribute signals.
func looksLikeHTTPServer(ev PackageEvidence, httpSurfaceIdent bool) bool {
	if ev.ImportsHTTPFramework && ev.HTTPFrameworkRoute {
		return true
	}
	if !ev.ImportsNetHTTP {
		return false
	}
	if httpSurfaceIdent || ev.HTTPSurfaceIdent {
		return true
	}
	if ev.HTTPMuxParam || ev.HTTPRouteRegister || ev.HTTPListenServe {
		return true
	}
	// A function that returns an http.Handler alone is a handler builder
	// (middleware, for example), not a server, so HTTPHandlerResult only
	// corroborates the signals above.
	if ev.HTTPFileServer {
		return true
	}
	// Tier 2: exported handler shape plus response-helper corroboration.
	if ev.HTTPHandlerSignature && ev.HTTPResponseHelper {
		return true
	}
	return false
}

func isHTTPSurfaceIdent(name string) bool {
	switch name {
	case "NewMux", "NewHandler", "Handler", "ServeHTTP":
		return true
	default:
		return false
	}
}

func isGRPCServerIdent(name string) bool {
	switch {
	case name == "Server":
		return true
	case strings.HasPrefix(name, "Register") && strings.HasSuffix(name, "Server"):
		return true
	default:
		return false
	}
}

func importAlias(imp *ast.ImportSpec) string {
	if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
		return imp.Name.Name
	}
	path := strings.Trim(imp.Path.Value, `"`)
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

func isHTTPFrameworkImport(path string) bool {
	switch path {
	case "github.com/gin-gonic/gin",
		"github.com/labstack/echo",
		"github.com/labstack/echo/v4",
		"github.com/go-chi/chi",
		"github.com/go-chi/chi/v5",
		"github.com/gorilla/mux",
		"github.com/gofiber/fiber",
		"github.com/gofiber/fiber/v2",
		"github.com/julienschmidt/httprouter",
		"github.com/grpc-ecosystem/grpc-gateway/runtime",
		"github.com/grpc-ecosystem/grpc-gateway/v2/runtime":
		return true
	default:
		return false
	}
}

func unwrapExpr(expr ast.Expr) ast.Expr {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		default:
			return expr
		}
	}
}

func isHTTPFrameworkRouteName(name string) bool {
	switch name {
	case "Handle", "HandleFunc", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS",
		"CONNECT", "TRACE", "Any", "Use", "Group", "Route", "Static", "StaticFS",
		"RegisterHandler", "RegisterService":
		return true
	default:
		return false
	}
}

func isCLIFrameworkImport(path string) bool {
	switch path {
	case "github.com/spf13/cobra",
		"github.com/urfave/cli",
		"github.com/urfave/cli/v2",
		"github.com/alecthomas/kong":
		return true
	default:
		return false
	}
}

func isJobFrameworkImport(path string) bool {
	switch path {
	case "github.com/hibiken/asynq",
		"github.com/riverqueue/river",
		"github.com/gocraft/work":
		return true
	default:
		return strings.Contains(path, "/celery") || strings.HasSuffix(path, "/rq")
	}
}

func isExternalDriverImport(path string) bool {
	switch {
	case strings.Contains(path, "neo4j-go-driver"):
		return true
	case strings.Contains(path, "meilisearch"):
		return true
	case path == "github.com/redis/go-redis" || strings.HasPrefix(path, "github.com/redis/go-redis/"):
		return true
	case path == "github.com/go-redis/redis" || strings.HasPrefix(path, "github.com/go-redis/redis/"):
		return true
	case path == "go.mongodb.org/mongo-driver" || strings.HasPrefix(path, "go.mongodb.org/mongo-driver/"):
		return true
	case path == "github.com/jackc/pgx" || strings.HasPrefix(path, "github.com/jackc/pgx/"):
		return true
	case path == "github.com/lib/pq":
		return true
	case path == "database/sql":
		return true
	case path == "google.golang.org/grpc":
		return true
	default:
		return false
	}
}

func noteHandlerMethod(byRecv map[string]map[string]bool, recv, method string) {
	switch method {
	case "Kind", "Validate", "Run":
	default:
		return
	}
	if byRecv[recv] == nil {
		byRecv[recv] = map[string]bool{}
	}
	byRecv[recv][method] = true
}

func hasJobHandlerTrio(byRecv map[string]map[string]bool) bool {
	for _, methods := range byRecv {
		if methods["Kind"] && methods["Validate"] && methods["Run"] {
			return true
		}
	}
	return false
}

func countStringSwitchCases(body *ast.BlockStmt) int {
	count := 0
	ast.Inspect(body, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		for _, stmt := range sw.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range cc.List {
				if _, ok := expr.(*ast.BasicLit); ok {
					count++
				}
			}
		}
		return true
	})
	return count
}

func receiverTypeName(fields *ast.FieldList) string {
	if fields == nil || len(fields.List) == 0 {
		return ""
	}
	expr := fields.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return ""
	}
	return ident.Name
}

func structHasJSONTag(expr ast.Expr) bool {
	st, ok := expr.(*ast.StructType)
	if !ok || st.Fields == nil {
		return false
	}
	for _, field := range st.Fields.List {
		if field.Tag == nil {
			continue
		}
		tag := field.Tag.Value
		if strings.Contains(tag, `json:"`) {
			return true
		}
	}
	return false
}

func compactPackageDoc(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.Join(strings.Fields(text), " ")
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i+1]
	}
	const maxRunes = 240
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	cut := runes[:maxRunes]
	for len(cut) > 0 && !unicode.IsSpace(cut[len(cut)-1]) {
		cut = cut[:len(cut)-1]
	}
	return strings.TrimSpace(string(cut)) + "…"
}

func normalizePath(path string) string {
	return filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(path), "./"))
}

func sortedKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
