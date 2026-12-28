package sourceindex

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/behaviorengineering/typology/internal/meaning"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// goScan collects one Go package's evidence from the facts its reader finds.
type goScan struct {
	ev                *PackageEvidence
	exportedDecls     map[string]struct{}
	exportedFuncs     map[string]struct{}
	exportedMethods   map[string]struct{}
	unexportedDecls   map[string]struct{}
	valueDecls        map[string]struct{}
	unexportedFuncs   map[string]struct{}
	unexportedMethods map[string]struct{}
	errorTypes        map[string]struct{}
	privateBodies     map[string]SymbolBody      // keyed by symbol name/method key
	handlerMethods    map[string]map[string]bool // receiver -> method names
	contract          contractTally
	shape             constructorShapes
	work              *goWorkShapes
}

func newGoScan(ev *PackageEvidence) *goScan {
	ev.ServerSigns, ev.AdapterSigns, ev.CommandSigns = &ServerSigns{}, &AdapterSigns{}, &CommandSigns{}
	return &goScan{
		ev:                ev,
		exportedDecls:     map[string]struct{}{},
		exportedFuncs:     map[string]struct{}{},
		exportedMethods:   map[string]struct{}{},
		unexportedDecls:   map[string]struct{}{},
		valueDecls:        map[string]struct{}{},
		unexportedFuncs:   map[string]struct{}{},
		unexportedMethods: map[string]struct{}{},
		errorTypes:        map[string]struct{}{},
		privateBodies:     map[string]SymbolBody{},
		handlerMethods:    map[string]map[string]bool{},
		contract:          contractTally{generators: map[string]struct{}{}},
		shape:             constructorShapes{interfaces: map[string]struct{}{}, results: map[string]struct{}{}},
		work:              newGoWorkShapes(),
	}
}

// maxGoScanners bounds how many packages are read at once: each parser holds on
// to memory, a few hundred megabytes in a large project.
const maxGoScanners = 4

// scanPackages reads every package, in the order of pkgs. The evidence's
// ImportUses are still keyed by import path, and names maps the import path of
// each first-party package to its name.
func scanPackages(repoRoot string, pkgs []listPackage, names map[string]string) ([]PackageEvidence, error) {
	var (
		useNames = withFrameworkNames(names)
		out      = make([]PackageEvidence, len(pkgs))
		errs     = make([]error, len(pkgs))
		next     atomic.Int64
		failed   atomic.Bool
		scanners sync.WaitGroup
	)
	for range min(maxGoScanners, min(runtime.GOMAXPROCS(0), len(pkgs))) {
		scanners.Go(func() {
			shared := meaning.NewGoReader()
			for !failed.Load() {
				i := int(next.Add(1)) - 1
				if i >= len(pkgs) {
					return
				}
				ev, err := scanPackage(repoRoot, pkgs[i], newTreeGoReader(shared))
				if err != nil {
					errs[i] = err
					failed.Store(true)
					return
				}
				// The trees behind the uses are large, so they go here.
				ev.ImportUses, ev.importUses = ev.importUses.result(useNames), nil
				out[i] = ev
			}
		})
	}
	scanners.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanPackage(repoRoot string, pkg listPackage, reader *treeGoReader) (PackageEvidence, error) {
	absDir, err := filepath.Abs(pkg.Dir)
	if err != nil {
		return PackageEvidence{}, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.scanPackage", "abs package dir").
			With("dir", pkg.Dir)
	}
	files, err := packageFiles(absDir, pkg)
	if err != nil {
		return PackageEvidence{}, err
	}
	ev := PackageEvidence{
		Path:     normalizePath(pkg.Dir),
		Name:     pkg.Name,
		Language: LangGo,
		Files:    make([]string, 0, len(files)),
	}
	scan := newGoScan(&ev)
	for _, file := range files {
		// go list GoFiles omits tests; skip explicitly so serving signals stay production-only.
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		abs := filepath.Join(absDir, file)
		rel, err := filepath.Rel(repoRoot, abs)
		if err != nil {
			return PackageEvidence{}, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.scanPackage", "rel file").
				With("file", abs)
		}
		ev.Files = append(ev.Files, normalizePath(rel))
		src, err := os.ReadFile(abs) //nolint:gosec // go list names the file.
		if err != nil {
			return PackageEvidence{}, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.scanPackage", "read file").
				With("file", abs)
		}
		if err := reader.read(abs, src, scan); err != nil {
			return PackageEvidence{}, err
		}
	}
	scan.finish()
	reader.finish(&ev)
	return ev, nil
}

func (s *goScan) finish() {
	ev := s.ev
	ev.ExportedDecls = sortedKeys(s.exportedDecls)
	if len(s.valueDecls) > 0 {
		ev.ValueDecls = sortedKeys(s.valueDecls)
	}
	ev.ExportedFuncs = sortedKeys(s.exportedFuncs)
	ev.ExportedMethods = sortedKeys(s.exportedMethods)
	ev.UnexportedDecls = sortedKeys(s.unexportedDecls)
	ev.UnexportedFuncs = sortedKeys(s.unexportedFuncs)
	ev.UnexportedMethods = sortedKeys(s.unexportedMethods)
	ev.ErrorTypes = sortedKeys(s.errorTypes)
	ev.PrivateOneHopBodies = oneHopPrivateBodies(ev.ExportedBodies, s.privateBodies)
	if hasJobHandlerTrio(s.handlerMethods) {
		ev.JobHandlerImpl = true
	}
	ev.WorkSigns = s.work.result()
	ev.DeliveryHint = deliveryHint(*ev, ev.HTTPSurfaceIdent)
	ev.GeneratedContract, ev.ContractGenerators = s.contract.result()
	ev.ConstructorReturnsInterface = s.shape.returnsOwnInterface()
}

// goFileNames are the names one file gives to the imports the rules follow.
type goFileNames struct {
	http, flag string
	fileWrites map[string]bool // local names of os and io/ioutil
	frameworks map[string]bool // local names of HTTP frameworks
}

func newGoFileNames() goFileNames {
	return goFileNames{fileWrites: map[string]bool{}, frameworks: map[string]bool{}}
}

// packageDoc keeps the first package comment.
func (s *goScan) packageDoc(text string) {
	if s.ev.PackageDoc == "" {
		s.ev.PackageDoc = compactPackageDoc(text)
	}
}

func (s *goScan) addImport(path, alias string, names *goFileNames) {
	ev := s.ev
	switch path {
	case goHTTPImport:
		ev.ImportsNetHTTP = true
		names.http = alias
	case "flag":
		names.flag = alias
	case "os", "io/ioutil":
		names.fileWrites[alias] = true
	case "os/exec":
		ev.ImportsOsExec = true
	case "google.golang.org/grpc":
		ev.ImportsGRPC = true
	}
	if strings.HasPrefix(path, "go.opentelemetry.io/") {
		ev.ImportsOTel = true
	}
	if strings.HasPrefix(path, "github.com/prometheus/client_golang") {
		ev.ImportsPrometheus = true
	}
	if isHTTPFrameworkImport(path) {
		ev.ImportsHTTPFramework = true
		names.frameworks[alias] = true
	}
	if isCLIFrameworkImport(path) {
		ev.ImportsCLIFramework = true
	}
	if isJobFrameworkImport(path) {
		ev.ImportsJobFramework = true
	}
	if isExternalDriverImport(path) {
		ev.ImportsExternalDriver = true
	}
	if isTestFrameworkImport(path) {
		ev.ImportsTestFramework = true
	}
}

// goTypeShape is a parameter's or a result's type, as far as the rules read
// one. Every field is empty for a type they do not know.
type goTypeShape struct {
	// pkg and name are the type as written, behind any pointers.
	pkg, name string
	pointer   bool
	// strings reports a []string.
	strings bool
	// mapTo is the name of the values in a map keyed by string.
	mapTo string
}

// goSignature has one entry for each written type, however many names share it.
type goSignature struct {
	params, results []goTypeShape
}

func (g goSignature) takes(pkg, name string) bool {
	return slices.ContainsFunc(g.params, func(p goTypeShape) bool { return p.pkg == pkg && p.name == name })
}

func (g goSignature) returns(is func(goTypeShape) bool) bool {
	return slices.ContainsFunc(g.results, is)
}

// addSurfaceName notes a name that a server package exports.
func (s *goScan) addSurfaceName(name string) {
	if isHTTPSurfaceIdent(name) {
		s.ev.HTTPSurfaceIdent = true
	}
	if isGRPCServerIdent(name) {
		s.ev.GRPCServerIdent = true
	}
}

// addMethod notes a method; recv is "" when the receiver's type has no plain name.
func (s *goScan) addMethod(recv, name, body string, sig goSignature, names goFileNames) {
	if recv == "" {
		return
	}
	key := recv + "." + name
	symbol := SymbolBody{Name: key, Kind: "method", Source: truncateBody(body)}
	noteHandlerMethod(s.handlerMethods, recv, name)
	if !isExportedGoName(name) {
		s.unexportedMethods[key] = struct{}{}
		s.privateBodies[key] = symbol
		return
	}
	s.exportedMethods[key] = struct{}{}
	s.ev.ExportedBodies = append(s.ev.ExportedBodies, symbol)
	s.addSurfaceName(name)
	s.addHTTPSignature(sig, names.http)
}

// goMainName names both a program's package and the function that starts it.
const goMainName = "main"

func (s *goScan) addFunc(name, body string, sig goSignature, names goFileNames) {
	if name == goMainName && s.ev.Name == goMainName {
		s.ev.HasMain = true
	}
	symbol := SymbolBody{Name: name, Kind: symbolBodyFunc, Source: truncateBody(body)}
	if !isExportedGoName(name) {
		s.unexportedFuncs[name] = struct{}{}
		s.privateBodies[name] = symbol
		// Unexported Register helpers still count as register surface when called.
		if name == "registerHandler" {
			s.ev.JobRegisterExport = true
		}
		return
	}
	s.exportedFuncs[name] = struct{}{}
	s.ev.ExportedBodies = append(s.ev.ExportedBodies, symbol)
	s.addSurfaceName(name)
	s.addHTTPSignature(sig, names.http)
	s.addRoleSignature(name, sig)
	s.shape.noteFunc(name, sig.results)
}

// goTypeDef is one type definition.
type goTypeDef struct {
	name, body string
	// isError reports a definition of the built-in error type itself.
	isError     bool
	isInterface bool
	// jsonTags reports a struct with a field tagged for JSON.
	jsonTags bool
}

func (s *goScan) addType(d goTypeDef) {
	symbol := SymbolBody{Name: d.name, Kind: symbolBodyType, Source: truncateBody(d.body)}
	if d.isError || strings.HasPrefix(d.name, "Err") || strings.HasSuffix(d.name, "Error") {
		s.errorTypes[d.name] = struct{}{}
		symbol.Kind = "error"
	}
	if isExportedGoName(d.name) {
		s.exportedDecls[d.name] = struct{}{}
		if d.isInterface {
			s.shape.interfaces[d.name] = struct{}{}
		}
		s.ev.ExportedBodies = append(s.ev.ExportedBodies, symbol)
		s.addSurfaceName(d.name)
	} else {
		s.unexportedDecls[d.name] = struct{}{}
		s.privateBodies[d.name] = symbol
	}
	if d.jsonTags {
		s.ev.JSONTags = true
	}
	if d.name == "JobRunner" {
		s.ev.PipelineRunnerType = true
	}
}

// addValue notes a package-level variable or constant.
func (s *goScan) addValue(name string) {
	if !isExportedGoName(name) {
		s.unexportedDecls[name] = struct{}{}
		return
	}
	if strings.HasPrefix(name, "Err") {
		s.errorTypes[name] = struct{}{}
	}
	s.exportedDecls[name] = struct{}{}
	s.valueDecls[name] = struct{}{}
	s.addSurfaceName(name)
}

// addEmbeds looks for go:embed in the comments above a definition.
func (s *goScan) addEmbeds(comments []string) {
	for _, c := range comments {
		text := strings.TrimSpace(c)
		if !strings.HasPrefix(text, "//go:embed") && !strings.HasPrefix(text, "/*go:embed") {
			continue
		}
		s.ev.GoEmbed = true
		text = strings.ToLower(text)
		for _, sign := range []string{".html", ".js", ".css", "static", "web", "ui/"} {
			if strings.Contains(text, sign) {
				s.ev.EmbedsStatic = true
			}
		}
	}
}

func (s *goScan) addHTTPSignature(sig goSignature, httpAlias string) {
	if httpAlias == "" {
		return
	}
	if sig.takes(httpAlias, "ServeMux") {
		s.ev.HTTPMuxParam = true
	}
	if sig.takes(httpAlias, "ResponseWriter") && sig.takes(httpAlias, "Request") {
		s.ev.HTTPHandlerSignature = true
	}
	if sig.returns(func(r goTypeShape) bool {
		return r.pkg == httpAlias && (r.name == goHandlerType || r.name == goHandlerFuncType)
	}) {
		s.ev.HTTPHandlerResult = true
	}
}

// addRoleSignature reads the role an exported function's name and signature suggest.
//
//nolint:goconst // the rule reads best as the function names it lists.
func (s *goScan) addRoleSignature(name string, sig goSignature) {
	ev := s.ev
	switch name {
	case "Enqueue", "Submit", "Delay":
		ev.JobEnqueueExport = true
	case "Register":
		ev.JobRegisterExport = true
	case "RunCLI", funcExecute:
		ev.CLIDispatchExport = true
	case "Sync":
		if sig.takes("context", goContextType) {
			ev.IngestSyncExport = true
		}
	case "Watch", "WatchPII":
		ev.IngestWatch = true
	case funcRun, "RunLoop":
		if sig.takes("context", goContextType) {
			ev.JobRunLoop = true
		}
		if sig.dispatchesCLI() {
			ev.CLIDispatchExport = true
		}
	case "NewJobRunner":
		ev.PipelineRunnerType = true
	case "Build", "Render":
		if sig.returnsLocalPage() {
			ev.ViewBuildExport = true
		}
	case "WritePayload":
		ev.ExportSurface = true
	}
	if strings.HasPrefix(name, constructorNew) &&
		sig.returns(func(r goTypeShape) bool { return strings.HasSuffix(r.name, goClientType) }) {
		ev.ClientConstructor = true
	}
	if slices.ContainsFunc(sig.params, func(p goTypeShape) bool { return p.name == "ModuleRegistry" || p.name == "Registry" }) {
		ev.PipelineRegistryParam = true
		if strings.HasPrefix(name, "Register") {
			ev.PipelineRegisterExport = true
		}
	}
	if sig.returns(func(r goTypeShape) bool { return strings.HasSuffix(r.mapTo, "Module") }) {
		ev.PipelineModuleMap = true
	}
	if strings.HasPrefix(name, "Export") || strings.HasPrefix(name, "Marshal") {
		ev.ExportSurface = true
	}
}

// dispatchesCLI reports a function that takes arguments and a stream.
func (g goSignature) dispatchesCLI() bool {
	return slices.ContainsFunc(g.params, func(p goTypeShape) bool { return p.strings }) &&
		(g.takes("io", "Writer") || g.takes("io", "Reader"))
}

// returnsLocalPage reports a first result named like a view of the package.
func (g goSignature) returnsLocalPage() bool {
	if len(g.results) == 0 {
		return false
	}
	switch g.results[0].name {
	case "Page", "Document", "View", "Model", "Screen", "Panel":
		return true
	default:
		return false
	}
}

// goCallShape is the function a call names.
type goCallShape struct {
	name string
	// member reports a name reached through a value or a package, and base is
	// that value or package when it is a plain name.
	member bool
	base   string
}

// addCall reads the serving and role evidence of one call in a function body.
//
//nolint:goconst // the rule reads best as the function names it lists.
func (s *goScan) addCall(call goCallShape, names goFileNames) {
	ev := s.ev
	switch call.name {
	case "Register", "registerHandler":
		ev.JobRegisterCall = true
	case "chunkFiles":
		ev.IngestIndexOps = true
	}
	if !call.member {
		return
	}
	s.addServingCall(call, names)
	switch call.name {
	case "UpsertChunks", "DeleteAllDocuments", "DeleteDocuments", "DeleteDocumentsByDocIDs",
		"AddDocuments", "IndexDocuments":
		ev.IngestIndexOps = true
	case "WriteFile", "Create", "MkdirAll":
		// Only a call on the os or io/ioutil import writes a file: a buffer's
		// Write or a record's Create does not.
		if names.fileWrites[call.base] {
			ev.ExportFileWrite = true
		}
	case "Parse":
		// flag and flags also cover a flag set held in a variable.
		if names.flag != "" && call.base == names.flag || call.base == "flag" || call.base == "flags" {
			ev.CLIFlagParse = true
		}
	case "AddCommand", funcExecute:
		ev.CLIFlagParse = true
		ev.CLISubcommand = true
	case "delay", "apply_async", "Enqueue", "Submit":
		ev.JobEnqueueExport = true
	}
}

// addServingCall reads what a call through a value or a package serves.
//
//nolint:goconst // the rule reads best as the function names it lists.
func (s *goScan) addServingCall(call goCallShape, names goFileNames) {
	ev := s.ev
	if names.http != "" && call.base == names.http {
		switch call.name {
		case "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS":
			ev.HTTPListenServe = true
		case "FileServer":
			ev.HTTPFileServer = true
		case "Error":
			ev.HTTPResponseHelper = true
		}
	}
	// Method calls on locals (mux.HandleFunc, r.GET) count when the package
	// imports a framework or net/http.
	if (call.name == "Handle" || call.name == "HandleFunc") && names.http != "" {
		ev.HTTPRouteRegister = true
	}
	if len(names.frameworks) > 0 && isHTTPFrameworkRouteName(call.name) {
		ev.HTTPFrameworkRoute = true
	}
}

// goStringType is Go's built-in string type.
const goStringType = "string"

// minSubcommandCases is how many literal switch cases in one function read as
// a dispatch on subcommands.
const minSubcommandCases = 3

func isExportedGoName(name string) bool {
	first, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(first)
}
