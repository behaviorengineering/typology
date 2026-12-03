package sourceindex

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/tsrepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

type typescriptPkg struct {
	RelPath string
	AbsDir  string
	Name    string
	Files   []string
	Imports []string
}

// BuildTypeScript scans TypeScript packages under repoRoot and returns an Index
// plus first-party import graph. Parsing uses pinned gotreesitter TypeScript
// and TSX grammars only (no CGO, no full grammar catalog).
func BuildTypeScript(repoRoot string) (Index, map[string][]string, error) {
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
	roots, err := tsrepo.FindRoots(absRepo)
	if err != nil {
		return Index{}, nil, err
	}
	if len(roots) == 0 {
		return Index{Packages: map[string]PackageEvidence{}}, map[string][]string{}, nil
	}

	tsLang := typescript.Language()
	tsxLang := tsx.Language()
	tsParser := gts.NewParser(tsLang)
	tsxParser := gts.NewParser(tsxLang)

	index := Index{Packages: make(map[string]PackageEvidence)}
	pkgsByPath := map[string]typescriptPkg{}
	nameToPath := map[string]string{}
	for _, root := range roots {
		pkgs, err := listTypeScriptPackages(absRepo, root.Dir)
		if err != nil {
			return Index{}, nil, err
		}
		for _, pkg := range pkgs {
			ev, imports, err := scanTypeScriptPackage(absRepo, pkg, tsLang, tsxLang, tsParser, tsxParser)
			if err != nil {
				return Index{}, nil, err
			}
			pkg.Imports = imports
			key := normalizePath(ev.Path)
			index.Packages[key] = ev
			pkgsByPath[key] = pkg
			if pkg.Name != "" {
				if prev, ok := nameToPath[pkg.Name]; !ok || len(key) < len(prev) {
					nameToPath[pkg.Name] = key
				}
			}
			nameToPath[key] = key
		}
	}

	graph := collectTypeScriptImportGraph(absRepo, pkgsByPath, nameToPath)
	return index, graph, nil
}

func listTypeScriptPackages(absRepo, projectRoot string) ([]typescriptPkg, error) {
	var out []typescriptPkg
	seen := map[string]struct{}{}
	err := filepath.WalkDir(projectRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		if tsrepo.SkipDir(d.Name()) && path != projectRoot {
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
			return err
		}
		var tsFiles []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := e.Name()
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
		out = append(out, typescriptPkg{
			RelPath: relSlash,
			AbsDir:  path,
			Name:    filepath.Base(path),
			Files:   tsFiles,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

func scanTypeScriptPackage(
	absRepo string,
	pkg typescriptPkg,
	tsLang, tsxLang *gts.Language,
	tsParser, tsxParser *gts.Parser,
) (PackageEvidence, []string, error) {
	ev := PackageEvidence{
		Path:     pkg.RelPath,
		Name:     pkg.Name,
		Language: LangTypeScript,
		Files:    make([]string, 0, len(pkg.Files)),
	}
	exportedDecls := map[string]struct{}{}
	exportedFuncs := map[string]struct{}{}
	exportedMethods := map[string]struct{}{}
	var exportedBodies []SymbolBody
	var imports []string
	seenImport := map[string]struct{}{}

	for _, file := range pkg.Files {
		abs := filepath.Join(pkg.AbsDir, file)
		rel, err := filepath.Rel(absRepo, abs)
		if err != nil {
			return PackageEvidence{}, nil, terrors.Wrap(err, terrors.CodeInternal, "sourceindex.scanTypeScriptPackage", "rel file").
				With("file", abs)
		}
		ev.Files = append(ev.Files, normalizePath(rel))
		raw, err := os.ReadFile(abs)
		if err != nil {
			return PackageEvidence{}, nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.scanTypeScriptPackage", "read file").
				With("file", abs)
		}
		lang, parser := tsLang, tsParser
		if strings.HasSuffix(file, ".tsx") {
			lang, parser = tsxLang, tsxParser
		}
		tree, err := parser.Parse(raw)
		if err != nil {
			continue
		}
		root := tree.RootNode()
		walkTSNode(root, lang, raw, false, "", &ev, exportedDecls, exportedFuncs, exportedMethods, &exportedBodies, &imports, seenImport)
		tree.Release()
	}
	ev.ExportedDecls = sortedKeys(exportedDecls)
	ev.ExportedFuncs = sortedKeys(exportedFuncs)
	ev.ExportedMethods = sortedKeys(exportedMethods)
	ev.ExportedBodies = exportedBodies
	if ev.HasMain {
		ev.DeliveryHint = DeliveryCLI
	} else if looksLikeHTTPServer(ev, false) {
		ev.DeliveryHint = DeliveryServerHTTP
	} else if looksLikeShapePackage(ev) {
		ev.DeliveryHint = DeliveryDTO
	}
	sort.Strings(imports)
	return ev, imports, nil
}

func walkTSNode(
	n *gts.Node,
	lang *gts.Language,
	src []byte,
	exported bool,
	className string,
	ev *PackageEvidence,
	exportedDecls, exportedFuncs, exportedMethods map[string]struct{},
	exportedBodies *[]SymbolBody,
	imports *[]string,
	seenImport map[string]struct{},
) {
	if n == nil {
		return
	}
	typ := n.Type(lang)
	switch typ {
	case "export_statement":
		if srcNode := n.ChildByFieldName("source", lang); srcNode != nil {
			recordTSImport(srcNode.Text(src), imports, seenImport)
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			walkTSNode(n.NamedChild(i), lang, src, true, className, ev, exportedDecls, exportedFuncs, exportedMethods, exportedBodies, imports, seenImport)
		}
		return
	case "import_statement":
		if srcNode := n.ChildByFieldName("source", lang); srcNode != nil {
			recordTSImport(srcNode.Text(src), imports, seenImport)
			markTypeScriptImport(ev, unquoteTSString(srcNode.Text(src)))
		}
		return
	case "call_expression":
		inspectTSCall(n, lang, src, ev, imports, seenImport)
	case "interface_declaration", "type_alias_declaration", "enum_declaration":
		name := tsFieldName(n, lang, src)
		if exported && name != "" {
			exportedDecls[name] = struct{}{}
			*exportedBodies = append(*exportedBodies, SymbolBody{Name: name, Kind: "type", Source: tsSnippet(src, n)})
		}
		if typ == "interface_declaration" || typ == "type_alias_declaration" {
			ev.JSONTags = true
		}
	case "class_declaration", "abstract_class_declaration":
		name := tsFieldName(n, lang, src)
		nextClass := className
		if name != "" {
			nextClass = name
			if exported {
				exportedDecls[name] = struct{}{}
				*exportedBodies = append(*exportedBodies, SymbolBody{Name: name, Kind: "type", Source: tsSnippet(src, n)})
			}
			if name == "Client" || strings.HasSuffix(name, "Client") {
				ev.ClientConstructor = true
			}
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			walkTSNode(n.NamedChild(i), lang, src, exported, nextClass, ev, exportedDecls, exportedFuncs, exportedMethods, exportedBodies, imports, seenImport)
		}
		return
	case "function_declaration", "generator_function_declaration":
		name := tsFieldName(n, lang, src)
		if exported && name != "" {
			exportedFuncs[name] = struct{}{}
			*exportedBodies = append(*exportedBodies, SymbolBody{Name: name, Kind: "func", Source: tsSnippet(src, n)})
			collectPythonRoleFuncName(name, ev)
		}
	case "method_definition", "public_field_definition", "abstract_method_signature":
		name := tsFieldName(n, lang, src)
		if exported && className != "" && name != "" {
			exportedMethods[className+"."+name] = struct{}{}
			collectPythonRoleFuncName(name, ev)
		}
		if name == "main" && className == "" {
			ev.HasMain = true
		}
	case "lexical_declaration", "variable_declaration":
		if exported {
			collectTSExportedBindings(n, lang, src, exportedDecls, exportedFuncs, exportedBodies)
		}
	case "decorator":
		text := strings.ToLower(n.Text(src))
		if strings.Contains(text, "get(") || strings.Contains(text, "post(") ||
			strings.Contains(text, "controller(") || strings.Contains(text, "put(") ||
			strings.Contains(text, "patch(") || strings.Contains(text, "delete(") {
			ev.HTTPSurfaceIdent = true
			ev.ImportsNetHTTP = true
			ev.HTTPFrameworkRoute = true
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		walkTSNode(n.NamedChild(i), lang, src, exported, className, ev, exportedDecls, exportedFuncs, exportedMethods, exportedBodies, imports, seenImport)
	}
}

func collectTSExportedBindings(
	n *gts.Node,
	lang *gts.Language,
	src []byte,
	exportedDecls, exportedFuncs map[string]struct{},
	exportedBodies *[]SymbolBody,
) {
	for i := 0; i < n.NamedChildCount(); i++ {
		child := n.NamedChild(i)
		if child == nil || child.Type(lang) != "variable_declarator" {
			continue
		}
		name := tsFieldName(child, lang, src)
		if name == "" {
			continue
		}
		value := child.ChildByFieldName("value", lang)
		kind := "value"
		if value != nil {
			switch value.Type(lang) {
			case "arrow_function", "function_expression", "generator_function":
				kind = "func"
				exportedFuncs[name] = struct{}{}
			default:
				exportedDecls[name] = struct{}{}
			}
		} else {
			exportedDecls[name] = struct{}{}
		}
		*exportedBodies = append(*exportedBodies, SymbolBody{Name: name, Kind: kind, Source: tsSnippet(src, child)})
	}
}

func inspectTSCall(
	n *gts.Node,
	lang *gts.Language,
	src []byte,
	ev *PackageEvidence,
	imports *[]string,
	seenImport map[string]struct{},
) {
	fn := n.ChildByFieldName("function", lang)
	if fn == nil {
		return
	}
	fnType := fn.Type(lang)
	if fnType == "identifier" && fn.Text(src) == "require" {
		if spec := firstTSStringArg(n, lang, src); spec != "" {
			recordTSImport(spec, imports, seenImport)
			markTypeScriptImport(ev, spec)
		}
		return
	}
	if fnType == "import" {
		if spec := firstTSStringArg(n, lang, src); spec != "" {
			recordTSImport(spec, imports, seenImport)
			markTypeScriptImport(ev, spec)
		}
		return
	}
	name := tsMemberTail(fn, lang, src)
	switch name {
	case "get", "post", "put", "patch", "delete", "use", "listen", "all":
		ev.HTTPRouteRegister = true
		ev.HTTPFrameworkRoute = true
		ev.HTTPSurfaceIdent = true
		ev.ImportsNetHTTP = true
	}
}

func firstTSStringArg(call *gts.Node, lang *gts.Language, src []byte) string {
	args := call.ChildByFieldName("arguments", lang)
	if args == nil {
		return ""
	}
	for i := 0; i < args.NamedChildCount(); i++ {
		child := args.NamedChild(i)
		if child == nil {
			continue
		}
		switch child.Type(lang) {
		case "string", "string_fragment":
			return unquoteTSString(child.Text(src))
		}
	}
	return ""
}

func tsMemberTail(n *gts.Node, lang *gts.Language, src []byte) string {
	if n == nil {
		return ""
	}
	switch n.Type(lang) {
	case "identifier", "property_identifier":
		return n.Text(src)
	case "member_expression", "optional_member_expression":
		if prop := n.ChildByFieldName("property", lang); prop != nil {
			return prop.Text(src)
		}
	}
	return ""
}

func tsFieldName(n *gts.Node, lang *gts.Language, src []byte) string {
	if n == nil {
		return ""
	}
	if name := n.ChildByFieldName("name", lang); name != nil {
		return strings.TrimSpace(name.Text(src))
	}
	return ""
}

func tsSnippet(src []byte, n *gts.Node) string {
	if n == nil {
		return ""
	}
	text := n.Text(src)
	if len(text) > 400 {
		return text[:400]
	}
	return text
}

func recordTSImport(raw string, imports *[]string, seen map[string]struct{}) {
	spec := unquoteTSString(raw)
	if spec == "" {
		return
	}
	if _, ok := seen[spec]; ok {
		return
	}
	seen[spec] = struct{}{}
	*imports = append(*imports, spec)
}

func unquoteTSString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 {
		switch s[0] {
		case '"', '\'', '`':
			if s[len(s)-1] == s[0] {
				s = s[1 : len(s)-1]
			}
		}
	}
	return strings.TrimSpace(s)
}

func markTypeScriptImport(ev *PackageEvidence, spec string) {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.HasPrefix(spec, ".") {
		return
	}
	top := spec
	if i := strings.Index(spec, "/"); i >= 0 {
		if strings.HasPrefix(spec, "@") {
			if j := strings.Index(spec[1:], "/"); j >= 0 {
				top = spec[:j+2]
			}
		} else {
			top = spec[:i]
		}
	}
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

func collectTypeScriptImportGraph(absRepo string, pkgs map[string]typescriptPkg, nameToPath map[string]string) map[string][]string {
	packageKeys := map[string]struct{}{}
	for k := range pkgs {
		packageKeys[k] = struct{}{}
	}
	graph := map[string][]string{}
	for path, pkg := range pkgs {
		seen := map[string]struct{}{}
		var targets []string
		for _, spec := range pkg.Imports {
			target := resolveTypeScriptImport(absRepo, pkg, spec, packageKeys, nameToPath)
			if target == "" || target == path {
				continue
			}
			if _, dup := seen[target]; dup {
				continue
			}
			seen[target] = struct{}{}
			targets = append(targets, target)
		}
		if len(targets) > 0 {
			sort.Strings(targets)
			graph[path] = targets
		}
	}
	return graph
}

func resolveTypeScriptImport(
	absRepo string,
	from typescriptPkg,
	spec string,
	packageKeys map[string]struct{},
	nameToPath map[string]string,
) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	if strings.HasPrefix(spec, ".") {
		target := filepath.Clean(filepath.Join(from.AbsDir, spec))
		rel, err := filepath.Rel(absRepo, target)
		if err != nil {
			return ""
		}
		return longestPackagePrefix(trimTSExt(normalizePath(rel)), packageKeys)
	}
	if p, ok := nameToPath[spec]; ok {
		return p
	}
	top := spec
	if i := strings.Index(spec, "/"); i >= 0 && !strings.HasPrefix(spec, "@") {
		top = spec[:i]
	}
	if p, ok := nameToPath[top]; ok {
		return p
	}
	return ""
}

func longestPackagePrefix(rel string, packageKeys map[string]struct{}) string {
	cur := rel
	for cur != "" && cur != "." {
		if _, ok := packageKeys[cur]; ok {
			return cur
		}
		parent := normalizePath(filepath.Dir(cur))
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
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
	for _, s := range []string{".spec.ts", ".spec.tsx", ".test.ts", ".test.tsx", ".stories.ts", ".stories.tsx"} {
		if strings.HasSuffix(name, s) {
			return false
		}
	}
	return strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx") ||
		strings.HasSuffix(name, ".mts") || strings.HasSuffix(name, ".cts")
}
