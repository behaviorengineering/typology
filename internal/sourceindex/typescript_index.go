package sourceindex

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/behaviorengineering/typology/internal/gitignored"
	"github.com/behaviorengineering/typology/internal/meaning"
	"github.com/behaviorengineering/typology/internal/tsrepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

const maxTypeScriptFileBytes int64 = 8 << 20

// tsSourceExts are the TypeScript source extensions a bin or import maps to.
var tsSourceExts = []string{".ts", ".tsx", ".mts", ".cts"}

// tsResolvableExts are the extensions tsc tries for an import with none.
var tsResolvableExts = append(append([]string{}, tsSourceExts...), ".d.ts", ".js", ".jsx", ".mjs", ".cjs")

type typescriptPkg struct {
	RelPath string
	AbsDir  string
	Name    string
	NPMName string
	Files   []string
	Imports []string
	// uses holds what the package uses from each import specifier.
	uses map[string]*specUse
	// codegen holds the GraphQL Code Generator outputs of the package's project.
	codegen *tsCodegenOutputs
}

// BuildTypeScript scans TypeScript packages under repoRoot and returns an Index
// plus first-party import graph. Parsing uses pinned gotreesitter TypeScript
// and TSX grammars only (no CGO, no full grammar catalog).
func BuildTypeScript(repoRoot string) (Index, map[string][]string, error) {
	return BuildTypeScriptContext(context.Background(), repoRoot, nil)
}

// BuildTypeScriptContext scans TypeScript packages. Roots may be nil to discover.
func BuildTypeScriptContext(ctx context.Context, repoRoot string, roots []tsrepo.Root) (Index, map[string][]string, error) {
	if ctx == nil {
		return Index{}, nil, terrors.New(terrors.CodeInvalid, "sourceindex.BuildTypeScriptContext", "context is required")
	}
	repo := strings.TrimSpace(repoRoot)
	if repo == "" {
		return Index{}, nil, terrors.New(terrors.CodeInvalid, "sourceindex.BuildTypeScript", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Index{}, nil, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.BuildTypeScript", "abs repo").
			With("repo", repo)
	}
	if resolved, err := filepath.EvalSymlinks(absRepo); err == nil {
		absRepo = resolved
	}
	if roots == nil {
		roots, err = tsrepo.FindRootsContext(ctx, absRepo)
		if err != nil {
			return Index{}, nil, err
		}
	}
	allRoots := roots
	roots = tsrepo.OutermostRoots(roots)
	if len(roots) == 0 {
		return Index{Packages: map[string]PackageEvidence{}}, map[string][]string{}, nil
	}

	reader := meaning.NewTypeScriptReader()
	index := Index{Packages: make(map[string]PackageEvidence)}
	pkgsByPath := map[string]typescriptPkg{}
	nameToPath := map[string]string{}
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return Index{}, nil, terrors.Wrap(err, terrors.CodeCanceled, "sourceindex.BuildTypeScriptContext", "walk").
				With("repo", absRepo)
		}
		pkgs, err := listTypeScriptPackages(ctx, absRepo, root.Dir)
		if err != nil {
			return Index{}, nil, err
		}
		for _, pkg := range pkgs {
			ev, imports, err := scanTypeScriptPackage(ctx, absRepo, pkg, reader, false, maxTypeScriptFileBytes)
			if err != nil {
				return Index{}, nil, err
			}
			pkg.Imports, pkg.uses = imports.specs, imports.uses
			key := normalizePath(ev.Path)
			index.Packages[key] = ev
			pkgsByPath[key] = pkg
			if pkg.Name != "" {
				if prev, ok := nameToPath[pkg.Name]; !ok || len(key) < len(prev) {
					nameToPath[pkg.Name] = key
				}
			}
			if pkg.NPMName != "" {
				nameToPath[pkg.NPMName] = key
			}
			nameToPath[key] = key
		}
	}

	if err := markBinEntrypoints(absRepo, allRoots, index); err != nil {
		return Index{}, nil, err
	}
	graph, counts, uses := collectTypeScriptImportGraph(absRepo, pkgsByPath, nameToPath)
	for key, c := range counts {
		ev := index.Packages[key]
		ev.SkippedFolderImports = c.skippedFolder
		ev.UnresolvedAliasImports = c.unresolvedAlias
		ev.UnresolvedRelativeImports = c.unresolvedRelative
		index.Packages[key] = ev
	}
	for key, u := range uses {
		ev := index.Packages[key]
		ev.ImportUses = u
		index.Packages[key] = ev
	}
	for key, ev := range index.Packages {
		if _, ok := graph[key]; !ok && len(ev.FrameworkUses) > 0 {
			// A package whose only imports are frameworks still needs a
			// node, so the assembly graph can draw its framework edges.
			graph[key] = nil
		}
	}
	return index, graph, nil
}

func listTypeScriptPackages(ctx context.Context, absRepo, projectRoot string) ([]typescriptPkg, error) {
	var out []typescriptPkg
	seen := map[string]struct{}{}
	outputs := newTSCodegenOutputs()
	ignored := gitignored.For(absRepo)
	err := filepath.WalkDir(projectRoot, func(path string, d os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return terrors.Wrap(walkErr, terrors.CodeUnavailable, "sourceindex.listTypeScriptPackages", "walk").
				With("path", path)
		}
		if !d.IsDir() {
			return nil
		}
		if path != projectRoot && ignored.Has(path) {
			return filepath.SkipDir
		}
		// A generated folder is walked, and keeps only its contract packages below.
		if tsrepo.SkipDir(d.Name()) && d.Name() != tsGeneratedFolder && path != projectRoot {
			return filepath.SkipDir
		}
		switch d.Name() {
		case "tests", "test", "__tests__", "e2e":
			if path != projectRoot {
				return filepath.SkipDir
			}
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.listTypeScriptPackages", "readdir").
				With("path", path)
		}
		var tsFiles []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			if tsCodegenConfigs[n] {
				if err := outputs.addConfig(filepath.Join(path, n)); err != nil {
					return err
				}
			}
			if isTypeScriptSourceFile(n) {
				tsFiles = append(tsFiles, n)
			}
		}
		if len(tsFiles) == 0 {
			return nil
		}
		rel, err := filepath.Rel(absRepo, path)
		if err != nil {
			return terrors.Wrap(err, terrors.CodeInternal, "sourceindex.listTypeScriptPackages", "rel").
				With("path", path)
		}
		relSlash := normalizePath(rel)
		if _, ok := seen[relSlash]; ok {
			return nil
		}
		seen[relSlash] = struct{}{}
		sort.Strings(tsFiles)
		npmName, err := ReadNPMPackageNameUp(path, projectRoot)
		if err != nil {
			return err
		}
		out = append(out, typescriptPkg{
			RelPath: relSlash,
			AbsDir:  path,
			Name:    filepath.Base(path),
			NPMName: npmName,
			Files:   tsFiles,
			codegen: outputs,
		})
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, terrors.Wrap(err, terrors.CodeCanceled, "sourceindex.listTypeScriptPackages", "canceled")
		}
		if _, ok := terrors.CodeOf(err); ok {
			return nil, err
		}
		return nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.listTypeScriptPackages", "walk")
	}
	out, err = keepGeneratedContracts(projectRoot, out)
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

// keepGeneratedContracts drops the packages inside a generated folder that are
// not contracts, so mocks and other generated code stay skipped as before.
// It runs after the walk, when every codegen config in the project is read.
func keepGeneratedContracts(projectRoot string, pkgs []typescriptPkg) ([]typescriptPkg, error) {
	kept := pkgs[:0]
	for _, pkg := range pkgs {
		if underGeneratedFolder(projectRoot, pkg.AbsDir) {
			ok, err := tsPackageIsContract(pkg, pkg.codegen)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		kept = append(kept, pkg)
	}
	return kept, nil
}

// tsPackageImports are the import specifiers of one package, sorted, and what
// the package uses from each.
type tsPackageImports struct {
	specs []string
	uses  map[string]*specUse
}

func scanTypeScriptPackage(
	ctx context.Context,
	absRepo string,
	pkg typescriptPkg,
	reader *meaning.TypeScriptReader,
	includeBodies bool,
	fileBudget int64,
) (PackageEvidence, tsPackageImports, error) {
	ev := PackageEvidence{
		Path:     pkg.RelPath,
		Name:     pkg.Name,
		Language: LangTypeScript,
		Files:    make([]string, 0, len(pkg.Files)),
	}
	shapes := newTSShapes(&ev, includeBodies)
	uses := map[string]*specUse{}
	accessors := map[string]struct{}{}
	exportedVars := map[string]struct{}{}
	contract := contractTally{generators: map[string]struct{}{}}

	for _, file := range pkg.Files {
		if err := ctx.Err(); err != nil {
			return PackageEvidence{}, tsPackageImports{}, terrors.Wrap(err, terrors.CodeCanceled, "sourceindex.scanTypeScriptPackage", "canceled").
				With("file", file)
		}
		abs := filepath.Join(pkg.AbsDir, file)
		rel, err := filepath.Rel(absRepo, abs)
		if err != nil {
			return PackageEvidence{}, tsPackageImports{}, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.scanTypeScriptPackage", "rel file").
				With("file", abs)
		}
		ev.Files = append(ev.Files, normalizePath(rel))
		info, err := os.Stat(abs)
		if err != nil {
			return PackageEvidence{}, tsPackageImports{}, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.scanTypeScriptPackage", "stat file").
				With("file", abs)
		}
		if fileBudget > 0 && info.Size() > fileBudget {
			return PackageEvidence{}, tsPackageImports{}, terrors.New(terrors.CodeFailedPrecondition, "sourceindex.scanTypeScriptPackage", "TypeScript file exceeds harvest size budget").
				With("file", abs).With("limit_bytes", strconv.FormatInt(fileBudget, 10))
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			return PackageEvidence{}, tsPackageImports{}, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.scanTypeScriptPackage", "read file").
				With("file", abs)
		}
		contract.addGenerator(tsContractFile(abs, raw, pkg.codegen))
		tree, err := reader.Read(raw, strings.HasSuffix(file, ".tsx"))
		if err != nil {
			// Fail-closed on parse: skip file but keep inventory (syntax errors should not invent roles).
			ev.ParseFailures++
			continue
		}
		shapes.add(tree, raw)
		collectTSImportUses(tree, uses)
		collectTSModuleBindings(tree, raw, exportedVars, accessors)
		if tsDefaultExportsBehaviour(string(raw)) {
			ev.DefaultExportsBehaviour = true
		}
		if hasNestModuleWiring(tree) {
			ev.NestModuleWiring = true
		}
		if hasTopLevelEntryCall(tree) {
			ev.HasMain = true
		}
		if symbolFactsByPkg != nil {
			collectTSSymbols(tree, normalizePath(ev.Path), normalizePath(rel))
		}
	}
	ev.ExportedDecls = sortedKeys(shapes.decls)
	ev.ExportedFuncs = sortedKeys(shapes.funcs)
	ev.ExportedMethods = sortedKeys(shapes.methods)
	if len(accessors) > 0 {
		ev.GlobalAccessors = sortedKeys(accessors)
	}
	if len(exportedVars) > 0 {
		ev.ExportedVars = sortedKeys(exportedVars)
	}
	ev.FrameworkUses = tsFrameworkUses(uses)
	ev.GeneratedContract, ev.ContractGenerators = contract.result()
	if includeBodies {
		ev.ExportedBodies = shapes.bodies
	}
	ev.DeliveryHint = scriptDeliveryHint(ev)
	return ev, tsPackageImports{specs: sortedKeys(shapes.imports), uses: uses}, nil
}

// LoadTypeScriptPackageBodies re-parses a harvested package and returns full exported bodies.
func LoadTypeScriptPackageBodies(repoRoot string, ev PackageEvidence) (PackageEvidence, error) {
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return ev, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.LoadTypeScriptPackageBodies", "abs repo")
	}
	pkg := typescriptPkg{RelPath: ev.Path, Name: ev.Name, Files: make([]string, 0, len(ev.Files))}
	for _, rel := range ev.Files {
		pkg.Files = append(pkg.Files, filepath.Base(rel))
		if pkg.AbsDir == "" {
			pkg.AbsDir = filepath.Join(absRepo, filepath.Dir(rel))
		}
	}
	loaded, _, err := scanTypeScriptPackage(
		context.Background(),
		absRepo,
		pkg,
		meaning.NewTypeScriptReader(),
		true,
		maxTypeScriptFileBytes,
	)
	if err != nil {
		return ev, err
	}
	ev.ExportedBodies = loaded.ExportedBodies
	return ev, nil
}

func markTypeScriptImport(ev *PackageEvidence, spec string) {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.HasPrefix(spec, ".") {
		return
	}
	top := NPMImportTop(spec)
	switch top {
	case "express", "fastify", "koa", "hono", "next", "http", "https", "node:http", "node:https":
		ev.ImportsNetHTTP = true
		ev.HTTPSurfaceIdent = true
		if top != "http" && top != "https" && top != "node:http" && top != "node:https" {
			ev.ImportsHTTPFramework = true
		}
	case "@nestjs/common", "@nestjs/core", "@nestjs/platform-express":
		ev.ImportsNetHTTP = true
		ev.HTTPSurfaceIdent = true
		ev.ImportsHTTPFramework = true
	case "child_process", "node:child_process":
		ev.ImportsOsExec = true
	case "@grpc/grpc-js", "@grpc/proto-loader":
		ev.ImportsGRPC = true
	case "@opentelemetry/api", "@opentelemetry/sdk-node":
		ev.ImportsOTel = true
	case "prom-client":
		ev.ImportsPrometheus = true
	}
}

// tsEntryCalls are the functions whose top-level call marks an entry file.
var tsEntryCalls = map[string]struct{}{
	"main": {}, lifecycleBootstrap: {}, lifecycleStart: {}, "run": {}, "serve": {}, "NestFactory.create": {},
}

// hasTopLevelEntryCall reports whether a file's own statements, not a
// function body, call main, bootstrap, start, run, serve or
// NestFactory.create. The call may sit behind void or await, or start a
// chain such as main().catch(...).
func hasTopLevelEntryCall(f *meaning.File) bool {
	for _, stmt := range f.Decls {
		if isTSEntryCall(stmt) {
			return true
		}
	}
	return false
}

func isTSEntryCall(expr meaning.Node) bool {
	for {
		switch v := expr.(type) {
		case *meaning.Operation:
			if v.Op != "await" && v.Op != "void" || len(v.Operands) != 1 {
				return false
			}
			expr = v.Operands[0]
		case *meaning.Call:
			if v.New {
				return false
			}
			if _, ok := tsEntryCalls[tsDottedName(v.Callee)]; ok {
				return true
			}
			fn, ok := v.Callee.(*meaning.Member)
			if !ok {
				return false
			}
			expr = fn.Of
		default:
			return false
		}
	}
}

// tsDottedName returns a name such as NestFactory.create, or "" for any other
// expression.
func tsDottedName(n meaning.Node) string {
	switch v := n.(type) {
	case *meaning.Name:
		return v.Text
	case *meaning.Member:
		if of := tsDottedName(v.Of); of != "" {
			return of + "." + v.Name
		}
	}
	return ""
}

// markBinEntrypoints marks the package holding each source file that a
// package.json bin names. A bin that points at built output, such as
// dist/cli.js, has no source file and marks nothing. The main field and
// start scripts are not read.
func markBinEntrypoints(absRepo string, roots []tsrepo.Root, index Index) error {
	for _, root := range roots {
		bins, err := ReadNPMBin(root.Dir)
		if err != nil {
			return err
		}
		for _, bin := range bins {
			file := tsSourceFile(filepath.Join(root.Dir, filepath.FromSlash(bin)))
			if file == "" {
				continue
			}
			rel, err := filepath.Rel(absRepo, filepath.Dir(file))
			if err != nil {
				continue
			}
			key := normalizePath(rel)
			ev, ok := index.Packages[key]
			if !ok {
				continue
			}
			ev.HasMain = true
			ev.DeliveryHint = DeliveryCLI
			index.Packages[key] = ev
		}
	}
	return nil
}

// tsSourceFile returns the TypeScript source file an import or bin target
// names, mapping a .js name to its .ts source, or "" when there is none.
func tsSourceFile(abs string) string {
	base := trimTSExt(abs)
	for _, ext := range tsSourceExts {
		if isFile(base + ext) {
			return base + ext
		}
	}
	return ""
}

// tsImportCounts are the imports of one package that got no edge, by reason.
type tsImportCounts struct {
	skippedFolder      int
	unresolvedAlias    int
	unresolvedRelative int
}

// collectTypeScriptImportGraph resolves each package's imports to first-party
// packages. It also returns, per importing package, the imports that got no
// edge because they point into a skipped folder, or are aliases or relative
// paths that resolve to no file, and what the package uses from each package
// it imports, merged over the specifiers that resolve to it.
func collectTypeScriptImportGraph(
	absRepo string,
	pkgs map[string]typescriptPkg,
	nameToPath map[string]string,
) (map[string][]string, map[string]tsImportCounts, map[string]map[string]ImportUse) {
	r := tsImportResolver{
		absRepo:     absRepo,
		packageKeys: map[string]struct{}{},
		nameToPath:  nameToPath,
		aliases:     map[string]tsrepo.PathAliases{},
	}
	for k := range pkgs {
		r.packageKeys[k] = struct{}{}
	}
	graph := map[string][]string{}
	counts := map[string]tsImportCounts{}
	uses := map[string]map[string]ImportUse{}
	for path, pkg := range pkgs {
		seen := map[string]*specUse{}
		var targets []string
		for _, spec := range pkg.Imports {
			res := r.resolve(pkg, spec)
			switch {
			case res.intoSkipped:
				c := counts[path]
				c.skippedFolder++
				counts[path] = c
				continue
			case res.unresolvedAlias:
				c := counts[path]
				c.unresolvedAlias++
				counts[path] = c
				continue
			case res.unresolvedRelative:
				c := counts[path]
				c.unresolvedRelative++
				counts[path] = c
				continue
			}
			if res.target == "" || res.target == path {
				continue
			}
			if merged, dup := seen[res.target]; dup {
				merged.merge(pkg.uses[spec])
				continue
			}
			merged := newSpecUse()
			merged.merge(pkg.uses[spec])
			seen[res.target] = merged
			targets = append(targets, res.target)
		}
		if len(targets) > 0 {
			sort.Strings(targets)
			graph[path] = targets
			byTarget := make(map[string]ImportUse, len(seen))
			for target, u := range seen {
				byTarget[target] = u.importUse()
			}
			uses[path] = byTarget
		}
	}
	return graph, counts, uses
}

// tsImportResolver resolves TypeScript import specifiers to first-party
// packages. It caches the tsconfig path aliases that apply to each folder.
type tsImportResolver struct {
	absRepo     string
	packageKeys map[string]struct{}
	nameToPath  map[string]string
	aliases     map[string]tsrepo.PathAliases
}

// tsImportResult is where one import points. At most one field is set.
type tsImportResult struct {
	// target is the first-party package, or "" for an external import.
	target string
	// intoSkipped marks an import whose target sits inside a folder that
	// tsrepo.SkipDir skips. It gets no edge, rather than one to the nearest
	// package above that folder.
	intoSkipped bool
	// unresolvedAlias marks an alias-shaped import that resolves to no file.
	unresolvedAlias bool
	// unresolvedRelative marks a relative import whose target does not exist.
	unresolvedRelative bool
}

// resolve follows the order tsc uses: relative paths, then the nearest
// tsconfig's paths patterns, then its baseUrl, then package names.
func (r tsImportResolver) resolve(from typescriptPkg, spec string) tsImportResult {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return tsImportResult{}
	}
	if strings.HasPrefix(spec, ".") {
		abs := filepath.Clean(filepath.Join(from.AbsDir, spec))
		res := r.atPath(abs)
		// A missing file in an existing folder, such as build-time codegen
		// beside committed code, still belongs to that folder's package. A
		// missing folder would climb to an unrelated ancestor instead.
		if !res.intoSkipped && !tsTargetExists(abs) && !isDir(filepath.Dir(abs)) {
			return tsImportResult{unresolvedRelative: true}
		}
		return res
	}
	aliases := r.aliasesFor(from.AbsDir)
	if targets, ok := aliases.Match(spec); ok {
		for _, t := range targets {
			if tsTargetExists(t) {
				return r.atPath(t)
			}
		}
		if len(targets) > 0 {
			if res := r.atPath(targets[0]); res.intoSkipped {
				return res
			}
		}
		return tsImportResult{unresolvedAlias: true}
	}
	if aliases.BaseURL != "" {
		if t := filepath.Join(aliases.BaseURL, filepath.FromSlash(spec)); tsTargetExists(t) {
			return r.atPath(t)
		}
	}
	if p, ok := r.nameToPath[spec]; ok {
		return tsImportResult{target: p}
	}
	if top := NPMImportTop(spec); top != "" {
		if p, ok := r.nameToPath[top]; ok {
			return tsImportResult{target: p}
		}
	}
	if aliasShaped(spec) {
		return tsImportResult{unresolvedAlias: true}
	}
	return tsImportResult{}
}

// atPath maps an absolute import target to the nearest package above it.
func (r tsImportResolver) atPath(abs string) tsImportResult {
	rel, err := filepath.Rel(r.absRepo, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return tsImportResult{}
	}
	pkg, intoSkipped := nearestTypeScriptPackage(r.absRepo, trimTSExt(normalizePath(rel)), r.packageKeys)
	return tsImportResult{target: pkg, intoSkipped: intoSkipped}
}

// aliasesFor returns the path aliases from the nearest tsconfig.json at or
// above dir, inside the repository. A tsconfig that cannot be read maps no
// imports: its alias imports then count as unresolved, which the summary
// shows, rather than failing the whole harvest.
func (r tsImportResolver) aliasesFor(dir string) tsrepo.PathAliases {
	if a, ok := r.aliases[dir]; ok {
		return a
	}
	var a tsrepo.PathAliases
	cfg := filepath.Join(dir, "tsconfig.json")
	switch {
	case isFile(cfg):
		if read, err := tsrepo.ReadPathAliases(r.absRepo, cfg); err == nil {
			a = read
		}
	case dir != r.absRepo && filepath.Dir(dir) != dir:
		a = r.aliasesFor(filepath.Dir(dir))
	}
	r.aliases[dir] = a
	return a
}

// aliasShaped reports an import that names no npm package: npm names never
// start with "@/", "~" or "#". "#" is a package.json subpath import.
func aliasShaped(spec string) bool {
	return strings.HasPrefix(spec, "@/") || strings.HasPrefix(spec, "~") || strings.HasPrefix(spec, "#")
}

// tsTargetExists reports whether an import target names a file or folder,
// trying the extensions tsc tries and mapping a .js import to its source.
func tsTargetExists(abs string) bool {
	if _, err := os.Stat(abs); err == nil {
		return true
	}
	base := trimTSExt(abs)
	for _, ext := range tsResolvableExts {
		if isFile(base + ext) {
			return true
		}
	}
	return false
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// nearestTypeScriptPackage climbs from the repo-relative import target to the
// nearest package. Packages are never listed inside a skipped folder, so a
// skipped folder met before any package means the target sits inside it, and
// intoSkipped is true. The target's own last segment counts as a folder only
// when it is a directory on disk, because "./build" may name build.ts.
func nearestTypeScriptPackage(absRepo, rel string, packageKeys map[string]struct{}) (pkg string, intoSkipped bool) {
	cur := rel
	for first := true; cur != "" && cur != "."; first = false {
		if _, ok := packageKeys[cur]; ok {
			return cur, false
		}
		if tsrepo.SkipDir(filepath.Base(cur)) && (!first || isDir(filepath.Join(absRepo, filepath.FromSlash(cur)))) {
			return "", true
		}
		parent := normalizePath(filepath.Dir(cur))
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func trimTSExt(path string) string {
	for _, ext := range []string{".tsx", ".ts", ".mts", ".cts", ".jsx", ".mjs", ".cjs", ".js"} {
		if strings.HasSuffix(path, ext) {
			return strings.TrimSuffix(path, ext)
		}
	}
	return path
}

func isTypeScriptSourceFile(name string) bool {
	if strings.HasPrefix(name, ".") {
		return false
	}
	if strings.HasSuffix(name, ".d.ts") {
		return false
	}
	for _, ext := range tsSourceExtensions {
		stem, ok := strings.CutSuffix(name, ext)
		if !ok {
			continue
		}
		for _, kind := range tsNonSourceKinds {
			if strings.HasSuffix(stem, kind) {
				return false
			}
		}
		return true
	}
	return false
}

// tsSourceExtensions are the extensions of TypeScript source files.
var tsSourceExtensions = []string{".ts", ".tsx", ".mts", ".cts"}

// tsNonSourceKinds mark test and story files, such as foo.test.ts or
// foo.spec.mts, which typology doesn't read as production code.
var tsNonSourceKinds = []string{".spec", ".test", ".stories"}
