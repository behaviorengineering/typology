package sourceindex

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/gorepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
	"gopkg.in/yaml.v3"
)

// Observed package roles from code evidence (never from folder names).
const (
	RoleEntrypoint    = "entrypoint"
	RoleHTTPSurface   = "server"
	RoleDTO           = "dto"
	RoleExecRunner    = "exec_runner"
	RoleAggregator    = "aggregator"
	RoleAdapter       = "adapter"
	RoleConfig        = "config"
	RoleObservability = "observability"
	RoleWorker        = "worker"
	RoleQueue         = "queue"
	RoleCLI           = "cli"
	RoleIngest        = "ingest"
	RoleValidation    = "validation"
	RoleLocator       = "locator"
	RoleCrypto        = "crypto"
	RolePrompt        = "prompt"
	RoleContainer     = "container"
	RolePipeline      = "pipeline"
	RoleView          = "view"
	RoleExport        = "export"
	// RoleContract is generated API code (protobuf, gRPC, OpenAPI, GraphQL).
	// Any package may import a contract, and a generator wrote its imports.
	RoleContract = "contract"
	// RoleTestSupport is code that only tests use, such as a harness that
	// starts the servers it tests. It sits in the outer ring with entrypoints.
	RoleTestSupport = "test_support"
	RoleUnknown     = "unknown"
)

// Edge kinds after role revisit.
const (
	EdgeFillsDTO     = "fills_dto"
	EdgeUsesRunner   = "uses_runner"
	EdgeServesServer = "serves_server"
	EdgeComposes     = "composes"
	EdgeReadsConfig  = "reads_config"
	EdgeImports      = "imports"
)

const (
	confidenceStage1     = 0.90
	confidenceStage2     = 0.80
	confidenceConflict   = 0.40
	confidencePublishBar = 0.80
)

// RoleNode is one package in the observed topology.
type RoleNode struct {
	Path           string   `yaml:"path" json:"path"`
	Role           string   `yaml:"role" json:"role"`
	Confidence     float64  `yaml:"confidence" json:"confidence"`
	Evidence       []string `yaml:"evidence,omitempty" json:"evidence,omitempty"`
	Modifiers      []string `yaml:"modifiers,omitempty" json:"modifiers,omitempty"`
	InspectedStage int      `yaml:"inspected_stage" json:"inspected_stage"`
	Language       string   `yaml:"language,omitempty" json:"language,omitempty"` // go|python|typescript
	CandidateRole  string   `yaml:"candidate_role,omitempty" json:"candidate_role,omitempty"`
	MechanicalRole string   `yaml:"mechanical_role,omitempty" json:"mechanical_role,omitempty"`
	LLMRole        string   `yaml:"llm_role,omitempty" json:"llm_role,omitempty"`
	Agreement      string   `yaml:"agreement,omitempty" json:"agreement,omitempty"`
	RLMIterations  int      `yaml:"rlm_iterations,omitempty" json:"rlm_iterations,omitempty"`
}

// Language identifiers for RoleNode.Language and PackageEvidence.Language.
const (
	LangGo         = "go"
	LangPython     = "python"
	LangTypeScript = "typescript"
)

// RoleEdge is a labeled import between packages after revisit.
type RoleEdge struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
	Kind string `yaml:"kind" json:"kind"`
}

// RoleTopology is the pre-cluster observed map.
type RoleTopology struct {
	Packages []RoleNode `yaml:"packages" json:"packages"`
	Edges    []RoleEdge `yaml:"edges,omitempty" json:"edges,omitempty"`
}

type roleCandidate struct {
	Role       string
	Stage      int
	Confidence float64
	Evidence   []string
}

// BuildRoleTopology classifies packages from AST evidence and the import graph.
// Stage 1 uses delivery hints; Stage 2 uses imports/interfaces; revisit labels edges.
// Folder/path names are never used as evidence.
func BuildRoleTopology(idx Index, importGraph map[string][]string) RoleTopology {
	paths := make([]string, 0, len(idx.Packages))
	for p := range idx.Packages {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	// gateGoServer rewrites evidence, so work on a copy of the caller's map.
	idx.Packages = maps.Clone(idx.Packages)

	nodes := make([]RoleNode, 0, len(paths))
	byPath := make(map[string]RoleNode, len(paths))
	for _, p := range paths {
		ev := idx.Packages[p]
		internalOut := countInternalImports(p, importGraph)
		ev, node := gateGoServer(ev, classifyPackage(ev, internalOut), internalOut)
		idx.Packages[p] = ev
		nodes = append(nodes, node)
		indexRoleNode(byPath, p, ev, node)
	}
	markConfiguredTelemetry(paths, nodes, byPath, idx, importGraph)
	promoteHandlerAssemblers(paths, nodes, byPath, idx, importGraph)
	markTestSupport(paths, nodes, byPath, idx, importGraph)
	markAppRunners(paths, nodes, byPath, idx, importGraph)
	settleCommands(paths, nodes, byPath, idx)

	edges := labelEdges(importGraph, byPath)
	nodes = revisitNodes(nodes, edges, byPath)
	for i := range nodes {
		if strings.TrimSpace(nodes[i].Language) == "" {
			lang := strings.TrimSpace(idx.Packages[nodes[i].Path].Language)
			if lang == "" {
				lang = LangGo
			}
			nodes[i].Language = lang
		}
	}

	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Path < nodes[j].Path })
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		return edges[i].Kind < edges[j].Kind
	})

	return RoleTopology{Packages: nodes, Edges: edges}
}

// indexRoleNode records node under the index key and each alias of its path.
func indexRoleNode(byPath map[string]RoleNode, key string, ev PackageEvidence, node RoleNode) {
	byPath[key] = node
	if _, pathOnly := SplitPackageKey(key); pathOnly != "" && pathOnly != key {
		byPath[pathOnly] = node
	}
	if evPath := normalizePath(ev.Path); evPath != key {
		byPath[evPath] = node
	}
}

// promoteHandlerAssemblers labels a package a server when it returns an
// http.Handler and imports a first-party server package. Such a package
// assembles routes from the servers it imports. Middleware, which only wraps
// a handler it is given, imports no server and keeps its first label. The
// roles of imported packages come from the first pass, so the rule never
// chains through packages it promoted itself.
func promoteHandlerAssemblers(paths []string, nodes []RoleNode, byPath map[string]RoleNode, idx Index, importGraph map[string][]string) {
	firstPass := make(map[string]string, len(byPath))
	for k, n := range byPath {
		firstPass[k] = n.Role
	}
	for i, p := range paths {
		ev := idx.Packages[p]
		role := nodes[i].Role
		if role == RoleHTTPSurface || role == RoleEntrypoint || role == RoleContract || !ev.ImportsNetHTTP || !ev.HTTPHandlerResult {
			continue
		}
		if !importsRole(importGraph[p], firstPass, RoleHTTPSurface) {
			continue
		}
		promoted := RoleNode{
			Path:           nodes[i].Path,
			Role:           RoleHTTPSurface,
			Confidence:     confidenceStage1,
			Evidence:       []string{"delivery:http", "imports_net_http", "http_handler_result", "assembles_servers"},
			InspectedStage: 1,
			Language:       nodes[i].Language,
		}
		promoted.Modifiers = collectModifiers(ev, RoleHTTPSurface)
		if promoted.Language == LangGo {
			gated, node := gateGoServer(ev, promoted, countInternalImports(p, importGraph))
			if ev.ServerSigns.judgeServer() == serverNo {
				node = nodes[i]
			}
			idx.Packages[p] = gated
			ev, promoted = gated, node
		}
		nodes[i] = promoted
		indexRoleNode(byPath, p, ev, promoted)
	}
}

func importsRole(imports []string, roles map[string]string, role string) bool {
	for _, imp := range imports {
		if roles[imp] == role {
			return true
		}
	}
	return false
}

func classifyPackage(ev PackageEvidence, internalOut int) RoleNode {
	node := classifyPackageBase(ev, internalOut)
	node.Modifiers = collectModifiers(ev, node.Role)
	lang := strings.TrimSpace(ev.Language)
	if lang == "" {
		lang = LangGo
	}
	node.Language = lang
	return node
}

func classifyPackageBase(ev PackageEvidence, internalOut int) RoleNode {
	path := normalizePath(ev.Path)

	// Stage 1: unique delivery hints take priority and do not compete.
	if ev.HasMain {
		return RoleNode{
			Path: path, Role: RoleEntrypoint, Confidence: confidenceStage1,
			Evidence: []string{"has_main"}, InspectedStage: 1,
		}
	}
	if ev.GeneratedContract {
		evidence := []string{"generated_contract"}
		for _, g := range ev.ContractGenerators {
			evidence = append(evidence, "generator:"+g)
		}
		return RoleNode{
			Path: path, Role: RoleContract, Confidence: confidenceStage1,
			Evidence: evidence, InspectedStage: 1,
		}
	}
	// Telemetry plumbing: HTTP that only serves or wraps telemetry is
	// observability, whatever its first-party import count.
	if isTelemetryPlumbing(ev) {
		return RoleNode{
			Path: path, Role: RoleObservability, Confidence: confidenceStage1,
			Evidence: telemetryPlumbingEvidence(ev), InspectedStage: 1,
		}
	}
	if ev.EmbedsStatic || looksLikeHTTPServer(ev, false) {
		evidence := []string{"delivery:http"}
		if ev.GoEmbed {
			evidence = append(evidence, "go_embed")
		}
		if ev.EmbedsStatic {
			evidence = append(evidence, "delivery:ui", "embeds_static")
		}
		if ev.ImportsNetHTTP {
			evidence = append(evidence, "imports_net_http")
		}
		if ev.HTTPSurfaceIdent {
			evidence = append(evidence, "http_surface_ident")
		}
		if ev.HTTPMuxParam {
			evidence = append(evidence, "http_mux_param")
		}
		if ev.HTTPRouteRegister {
			evidence = append(evidence, "http_route_register")
		}
		if ev.HTTPListenServe {
			evidence = append(evidence, "http_listen_serve")
		}
		if ev.HTTPHandlerResult {
			evidence = append(evidence, "http_handler_result")
		}
		if ev.HTTPFileServer {
			evidence = append(evidence, "http_file_server")
		}
		if ev.HTTPHandlerSignature && ev.HTTPResponseHelper {
			evidence = append(evidence, "http_handler_signature", "http_response_helper")
		}
		if ev.ImportsHTTPFramework && ev.HTTPFrameworkRoute {
			evidence = append(evidence, "http_framework_import", "http_framework_route")
		}
		return RoleNode{
			Path: path, Role: RoleHTTPSurface, Confidence: confidenceStage1,
			Evidence: evidence, InspectedStage: 1,
		}
	}
	if ev.ImportsGRPC && ev.GRPCServerIdent {
		evidence := []string{"delivery:grpc", "imports_grpc", "grpc_service"}
		return RoleNode{
			Path: path, Role: RoleHTTPSurface, Confidence: confidenceStage1,
			Evidence: evidence, InspectedStage: 1,
		}
	}
	// After delivery surfaces: otel/prometheus boot packages are observability.
	// HTTP/gRPC above already win when the same package also delivers.
	if looksLikeObservability(ev, internalOut) {
		evidence := []string{}
		if ev.ImportsOTel {
			evidence = append(evidence, "imports_otel")
		}
		if ev.ImportsPrometheus {
			evidence = append(evidence, "imports_prometheus")
		}
		return RoleNode{
			Path: path, Role: RoleObservability, Confidence: confidenceStage1,
			Evidence: evidence, InspectedStage: 1,
		}
	}
	if looksLikeWorker(ev) {
		return RoleNode{
			Path: path, Role: RoleWorker, Confidence: confidenceStage1,
			Evidence: workerEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeJobQueue(ev) {
		return RoleNode{
			Path: path, Role: RoleQueue, Confidence: confidenceStage1,
			Evidence: queueEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeValidation(ev) {
		return RoleNode{
			Path: path, Role: RoleValidation, Confidence: confidenceStage1,
			Evidence: validationEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeIngest(ev) {
		return RoleNode{
			Path: path, Role: RoleIngest, Confidence: confidenceStage1,
			Evidence: ingestEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeContainer(ev, internalOut) {
		return RoleNode{
			Path: path, Role: RoleContainer, Confidence: confidenceStage1,
			Evidence: containerEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeConfig(ev) && !looksLikeJobQueue(ev) && (internalOut <= 1 || hasConfigType(ev)) {
		return settleConfig(path, ev)
	}
	if looksLikeLocator(ev) {
		return RoleNode{
			Path: path, Role: RoleLocator, Confidence: confidenceStage1,
			Evidence: locatorEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikeCrypto(ev) {
		return RoleNode{
			Path: path, Role: RoleCrypto, Confidence: confidenceStage1,
			Evidence: cryptoEvidence(ev), InspectedStage: 1,
		}
	}
	if looksLikePrompt(ev) {
		return RoleNode{
			Path: path, Role: RolePrompt, Confidence: confidenceStage1,
			Evidence: promptEvidence(ev), InspectedStage: 1,
		}
	}
	if call, signs := judgeShape(ev); call != shapeNo {
		evidence := []string{"json_tags"}
		exports := len(ev.ExportedFuncs) + len(ev.ExportedMethods)
		if exports == 0 {
			evidence = append(evidence, "no_exported_funcs", "no_exported_methods")
		} else {
			evidence = append(evidence, "decl_heavy_export_surface")
		}
		if call == shapeDoubt {
			// Published as unknown, so no cable is judged on a doubtful role.
			return RoleNode{
				Path: path, Role: RoleUnknown, Confidence: confidenceConflict,
				Evidence: append(evidence, signs...), InspectedStage: 1, CandidateRole: RoleDTO,
			}
		}
		return RoleNode{
			Path: path, Role: RoleDTO, Confidence: confidenceStage1,
			Evidence: evidence, InspectedStage: 1,
		}
	}

	candidates := make([]roleCandidate, 0, 6)
	if looksLikeCLI(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleCLI, Stage: 2, Confidence: confidenceStage2,
			Evidence: cliEvidence(ev),
		})
	}
	if looksLikePipeline(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RolePipeline, Stage: 2, Confidence: confidenceStage2,
			Evidence: pipelineEvidence(ev),
		})
	}
	if looksLikeView(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleView, Stage: 2, Confidence: confidenceStage2,
			Evidence: viewEvidence(ev),
		})
	}
	if looksLikeExport(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleExport, Stage: 2, Confidence: confidenceStage2,
			Evidence: exportEvidence(ev),
		})
	}
	if ev.ImportsOsExec && exportsRunnerSurface(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleExecRunner, Stage: 2, Confidence: confidenceStage2,
			Evidence: []string{"imports_os_exec", "exports_run_surface"},
		})
	}
	if !looksLikePipeline(ev) && internalOut >= 2 && exportsOrchestration(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleAggregator, Stage: 2, Confidence: confidenceStage2,
			Evidence: []string{"orchestration_export", "internal_imports_ge_2"},
		})
	}
	if looksLikeAdapter(ev) {
		candidates = append(candidates, roleCandidate{
			Role: RoleAdapter, Stage: 2, Confidence: confidenceStage2,
			Evidence: adapterEvidence(ev),
		})
	}

	node := publishNode(path, candidates)
	if node.Role == RoleAdapter && ev.AdapterSigns.judgeAdapter() == adapterDoubt {
		// Published as unknown, so no cable is judged on a doubtful role.
		node.Role, node.CandidateRole, node.Confidence = RoleUnknown, RoleAdapter, confidenceConflict
	}
	return node
}

func publishNode(path string, candidates []roleCandidate) RoleNode {
	if len(candidates) == 0 {
		return RoleNode{
			Path:           path,
			Role:           RoleUnknown,
			Confidence:     0,
			InspectedStage: 2,
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Confidence != candidates[j].Confidence {
			return candidates[i].Confidence > candidates[j].Confidence
		}
		return candidates[i].Stage < candidates[j].Stage
	})
	best := candidates[0]
	if len(candidates) > 1 && candidates[1].Role != best.Role {
		return RoleNode{
			Path:           path,
			Role:           RoleUnknown,
			Confidence:     confidenceConflict,
			Evidence:       mergeEvidence(candidates),
			InspectedStage: best.Stage,
			CandidateRole:  best.Role,
		}
	}
	role := best.Role
	conf := best.Confidence
	if conf < confidencePublishBar {
		return RoleNode{
			Path:           path,
			Role:           RoleUnknown,
			Confidence:     conf,
			Evidence:       best.Evidence,
			InspectedStage: best.Stage,
			CandidateRole:  role,
		}
	}
	return RoleNode{
		Path:           path,
		Role:           role,
		Confidence:     conf,
		Evidence:       best.Evidence,
		InspectedStage: best.Stage,
	}
}

func collectModifiers(ev PackageEvidence, winnerRole string) []string {
	var mods []string
	add := func(role string, matches bool) {
		if matches && role != winnerRole {
			mods = append(mods, role)
		}
	}

	add(RoleCrypto, hasCryptoSignal(ev))
	add(RoleValidation, hasValidationSignal(ev))
	add(RoleConfig, hasConfigSignal(ev))
	add(RoleLocator, hasLocatorSignal(ev))
	add(RolePrompt, hasPromptSignal(ev))
	add(RoleContainer, hasContainerSignal(ev))
	add(RoleExport, hasExportSignal(ev))
	add(RolePipeline, hasPipelineSignal(ev))
	add(RoleAdapter, hasAdapterSignal(ev))
	add(RoleView, hasViewSignal(ev))
	add(RoleWorker, hasWorkerSignal(ev))
	add(RoleQueue, hasQueueSignal(ev))
	add(RoleCLI, hasCLISignal(ev))
	add(RoleIngest, hasIngestSignal(ev))
	add(RoleHTTPSurface, hasServerSignal(ev))
	add(RoleObservability, hasObservabilitySignal(ev))
	add(RoleExecRunner, hasExecRunnerSignal(ev))

	if len(mods) == 0 {
		return nil
	}
	sort.Strings(mods)
	return mods
}

func hasCryptoSignal(ev PackageEvidence) bool {
	return hasCryptoPair(ev)
}

func hasValidationSignal(ev PackageEvidence) bool {
	return hasValidationExport(ev) && hasValidationType(ev)
}

func hasConfigSignal(ev PackageEvidence) bool {
	return looksLikeConfig(ev)
}

func hasLocatorSignal(ev PackageEvidence) bool {
	return ev.LocatorSurface || locatorSignalCount(ev) >= 2
}

func hasPromptSignal(ev PackageEvidence) bool {
	return promptInstructionCount(ev) >= 3
}

func hasContainerSignal(ev PackageEvidence) bool {
	switch ev.Language {
	case LangGo:
		return hasGoContainerShape(ev)
	case LangTypeScript:
		return hasTSContainerShape(ev)
	case LangPython:
		return hasPyContainerShape(ev)
	}
	return hasContainerType(ev) && hasContainerLifecycle(ev)
}

func hasExportSignal(ev PackageEvidence) bool {
	return ev.ExportSurface && ev.ExportFileWrite
}

func hasPipelineSignal(ev PackageEvidence) bool {
	if ev.PipelineRunnerType && ev.PipelineRegistryParam {
		return true
	}
	if ev.PipelineRegisterExport && ev.PipelineRegistryParam {
		return true
	}
	return ev.PipelineRegisterExport && ev.PipelineModuleMap
}

func hasAdapterSignal(ev PackageEvidence) bool {
	return (exportsClientSurface(ev) || ev.ClientConstructor) && (ev.ImportsNetHTTP || ev.ImportsExternalDriver) &&
		ev.AdapterSigns.judgeAdapter() != adapterNo
}

func hasServerSignal(ev PackageEvidence) bool {
	return looksLikeHTTPServer(ev, false) || (ev.ImportsGRPC && ev.GRPCServerIdent)
}

func hasViewSignal(ev PackageEvidence) bool {
	return ev.ViewBuildExport && ev.JSONTags
}

func hasWorkerSignal(ev PackageEvidence) bool {
	return looksLikeWorker(ev)
}

func hasQueueSignal(ev PackageEvidence) bool {
	return looksLikeJobQueue(ev)
}

func hasCLISignal(ev PackageEvidence) bool {
	return looksLikeCLI(ev)
}

func hasIngestSignal(ev PackageEvidence) bool {
	return looksLikeIngest(ev)
}

// isTelemetryPlumbing reports whether a Go package's HTTP is only telemetry
// plumbing: every handler it registers comes from a telemetry library, or it
// only wraps traffic with otelhttp and starts no server of its own. A package
// that embeds a UI or serves gRPC stays a server.
func isTelemetryPlumbing(ev PackageEvidence) bool {
	if !hasObservabilitySignal(ev) || ev.EmbedsStatic || (ev.ImportsGRPC && ev.GRPCServerIdent) {
		return false
	}
	return ev.TelemetryServesOnly || (ev.TelemetryWrapsOnly && !ev.HTTPListenServe)
}

func telemetryPlumbingEvidence(ev PackageEvidence) []string {
	evidence := []string{"telemetry_plumbing"}
	if ev.TelemetryServesOnly {
		evidence = append(evidence, "telemetry_handlers_only")
	} else {
		evidence = append(evidence, "telemetry_wrapper_only")
	}
	if ev.ImportsOTel {
		evidence = append(evidence, "imports_otel")
	}
	if ev.ImportsPrometheus {
		evidence = append(evidence, "imports_prometheus")
	}
	return evidence
}

func hasObservabilitySignal(ev PackageEvidence) bool {
	return ev.ImportsOTel || ev.ImportsPrometheus
}

// maxObservabilityInternalImports caps first-party imports for the
// observability role. A telemetry package sits in the innermost layer, so it
// imports little of its own codebase. A package that imports OpenTelemetry or
// Prometheus and many first-party packages is instrumenting itself, which
// most packages in an instrumented codebase do, and falls through to the
// other rules. Imports of config packages do not count; see
// markConfiguredTelemetry.
const maxObservabilityInternalImports = 2

func looksLikeObservability(ev PackageEvidence, internalOut int) bool {
	return hasObservabilitySignal(ev) && internalOut <= maxObservabilityInternalImports
}

func hasExecRunnerSignal(ev PackageEvidence) bool {
	return ev.ImportsOsExec && exportsRunnerSurface(ev)
}

func mergeEvidence(cands []roleCandidate) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, c := range cands {
		for _, e := range c.Evidence {
			if _, ok := seen[e]; ok {
				continue
			}
			seen[e] = struct{}{}
			out = append(out, e)
		}
	}
	sort.Strings(out)
	return out
}

func exportsRunnerSurface(ev PackageEvidence) bool {
	for _, name := range ev.ExportedDecls {
		if name == "Runner" || name == "Exec" {
			return true
		}
	}
	hasRunOrCommand := false
	for _, name := range ev.ExportedFuncs {
		if name == "Run" || name == "Command" {
			hasRunOrCommand = true
		}
	}
	for _, name := range ev.ExportedMethods {
		base := methodBase(name)
		if base == "Run" || base == "Command" || base == "LookPath" {
			hasRunOrCommand = true
		}
	}
	return hasRunOrCommand
}

func exportsOrchestration(ev PackageEvidence) bool {
	for _, name := range ev.ExportedFuncs {
		if name == "Collect" || name == "Build" || name == "Assemble" {
			return true
		}
	}
	for _, name := range ev.ExportedMethods {
		base := methodBase(name)
		if base == "Collect" || base == "Build" || base == "Assemble" {
			return true
		}
	}
	return false
}

// maxShapeHelperExports caps helpers allowed on a dto / shape package.
// Larger surfaces stay unknown or win a later stage-2 role (aggregator, adapter).
const maxShapeHelperExports = 6

// hasBehaviourEvidence reports code that does work beyond holding data: process
// execution, file writes, or command-line dispatch. A shape carrier does none of
// these, and a Python package that binds a module-level logger does work, so any
// of them rules the package out of the dto shape, whatever its exports.
func hasBehaviourEvidence(ev PackageEvidence) bool {
	return ev.ImportsOsExec || ev.ExportFileWrite || ev.CLIDispatchExport ||
		ev.CLIFlagParse || ev.CLISubcommand || ev.ConstructorReturnsInterface ||
		hasModuleLogger(ev)
}

// moduleLoggerCalls are the calls that make a module-level logger, such as
// logger = logging.getLogger(__name__) or structlog.get_logger().
var moduleLoggerCalls = map[string]struct{}{"getLogger": {}, "get_logger": {}}

// hasModuleLogger reports a Python package that binds a logger at module
// level. A package that logs does work, so it is no shape carrier, however
// many data classes sit beside its behaviour class: in the corpus every
// Python shape package with a logger held a runner, workflow or factory,
// and no model package had one.
func hasModuleLogger(ev PackageEvidence) bool {
	for _, call := range ev.DeclCalls {
		name := call
		if i := strings.LastIndex(call, "."); i >= 0 {
			name = call[i+1:]
		}
		if _, ok := moduleLoggerCalls[name]; ok {
			return true
		}
	}
	return false
}

// shapeDeclCount counts the declarations that make a package a shape: its
// exported types, without module-level values such as logger, and without
// behaviour types, whose methods do more than convert, validate or format
// their data.
func shapeDeclCount(ev PackageEvidence) int {
	skip := behaviourTypes(ev.ExportedMethods)
	for _, name := range ev.ValueDecls {
		skip[name] = struct{}{}
	}
	n := 0
	for _, name := range ev.ExportedDecls {
		if _, ok := skip[name]; !ok {
			n++
		}
	}
	return n
}

// behaviourTypes returns the types among methods, each written Type.Method,
// that have a method beyond a data method such as from_dict, to_json,
// model_copy, String or Validate.
func behaviourTypes(methods []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, m := range methods {
		typ, name, ok := strings.Cut(m, ".")
		if ok && !isDataMethod(name) {
			out[typ] = struct{}{}
		}
	}
	return out
}

// dataMethodPrefixes start the name of a method that converts or validates
// its type's data: from_dict, to_json, as_kwargs, validate_name, FromProto,
// ToModel, AsMap, ValidateName.
var dataMethodPrefixes = []string{"from_", "to_", "as_", "validate_", "From", "To", "As", "Validate"}

// dataMethodNames are the other methods a data type carries: pydantic and
// dataclass copies and dumps, and Go's formatting and encoding methods.
var dataMethodNames = map[string]struct{}{
	"model_copy": {}, "model_dump": {}, "model_dump_json": {}, "model_validate": {},
	"model_validate_json": {}, "dict": {}, "json": {}, "copy": {}, "validate": {},
	"String": {}, "GoString": {}, "Error": {}, "MarshalJSON": {}, "UnmarshalJSON": {},
	"MarshalText": {}, "UnmarshalText": {}, "MarshalYAML": {}, "UnmarshalYAML": {},
}

func isDataMethod(name string) bool {
	if _, ok := dataMethodNames[name]; ok {
		return true
	}
	for _, prefix := range dataMethodPrefixes {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		// Go's To and As need a capital after them, so Token and Assign
		// stay behaviour.
		if rest == "" || prefix[len(prefix)-1] == '_' || ('A' <= rest[0] && rest[0] <= 'Z') {
			return true
		}
	}
	return false
}

// looksLikeShapePackage reports JSON/type carriers that may export a few helpers.
// Pure dto (json tags, no exports) still matches. HTTP packages never match:
// net/http importers are delivery or adapters, not shape wiring targets. Packages
// with behaviour evidence never match: a few exported functions that run commands
// or write files are a staging tool, and a constructor that returns the package's
// own interface hands out an implementation, so neither is a shape carrier.
func looksLikeShapePackage(ev PackageEvidence) bool {
	if !ev.JSONTags {
		return false
	}
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || (ev.ImportsGRPC && ev.GRPCServerIdent) {
		return false
	}
	if ev.ImportsNetHTTP {
		return false
	}
	if ev.ViewBuildExport {
		return false
	}
	if hasBehaviourEvidence(ev) {
		return false
	}
	if exportsOrchestration(ev) {
		return false
	}
	decls := shapeDeclCount(ev)
	exports := len(ev.ExportedFuncs) + len(ev.ExportedMethods)
	if exports == 0 {
		// Type-only package (classic dto). ExportedDecls may still name the structs.
		return true
	}
	if decls == 0 || exports > maxShapeHelperExports || decls < exports {
		return false
	}
	return true
}

func looksLikeConfig(ev PackageEvidence) bool {
	if ev.ImportsOTel || ev.ImportsPrometheus {
		return false
	}
	if ev.ConfigSigns != nil && ev.ConfigSigns.judgeConfig() == configNo {
		return false
	}
	hasLoad, hasSave := ev.ConfigSurface, false
	for _, name := range ev.ExportedFuncs {
		switch name {
		case "Load", "LoadWithOwnership", "LoadStackEnv", "Init":
			hasLoad = true
		case "Save":
			hasSave = true
		}
	}
	return hasLoad && (hasSave || ev.JSONTags || hasConfigType(ev))
}

func hasConfigType(ev PackageEvidence) bool {
	for _, name := range ev.ExportedDecls {
		switch name {
		case "Config", "Options", "Sections":
			return true
		}
		if strings.HasSuffix(name, "Config") || strings.HasSuffix(name, "Options") {
			return true
		}
	}
	return false
}

// looksLikeWorker reports job-handler implementations (Kind/Validate/Run trio or task decorators).
func looksLikeWorker(ev PackageEvidence) bool {
	if ev.JobHandlerImpl {
		return true
	}
	if ev.JobTaskDecorator {
		return true
	}
	return false
}

// looksLikeJobQueue reports a registry + enqueue + run surface (beats Load/Save config).
func looksLikeJobQueue(ev PackageEvidence) bool {
	if ev.ImportsJobFramework && ev.JobEnqueueExport {
		return true
	}
	hasRegister := ev.JobRegisterExport || ev.JobRegisterCall
	return hasRegister && ev.JobEnqueueExport && ev.JobRunLoop
}

// looksLikeIngest reports sync pipelines that upsert/delete/chunk into an index.
func looksLikeIngest(ev PackageEvidence) bool {
	if !ev.IngestSyncExport {
		return false
	}
	return ev.IngestIndexOps || ev.IngestWatch
}

// looksLikeValidation reports validator packages with Validate* exports and issue/report types.
func looksLikeValidation(ev PackageEvidence) bool {
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || looksLikeWorker(ev) || looksLikeJobQueue(ev) {
		return false
	}
	if !hasValidationExport(ev) || !hasValidationType(ev) {
		return false
	}
	return true
}

// looksLikeCLI reports a dispatch package (args + writers) with flag or
// subcommand evidence. A Go package that uses a command-line library must also
// build a command with it.
func looksLikeCLI(ev PackageEvidence) bool {
	if ev.ImportsCLIFramework && ev.CommandSigns != nil && ev.CommandSigns.judgeCommand() == commandNo {
		return false
	}
	if ev.ImportsCLIFramework && (ev.CLIDispatchExport || ev.CLISubcommand || ev.CLIFlagParse) {
		return true
	}
	if !ev.CLIDispatchExport {
		return false
	}
	return ev.CLIFlagParse || ev.CLISubcommand
}

// looksLikeAdapter reports HTTP or driver-backed external-service clients
// (never servers). A Go package needs code that reaches out, or a trace of it.
func looksLikeAdapter(ev PackageEvidence) bool {
	if ev.EmbedsStatic || looksLikeHTTPServer(ev, false) {
		return false
	}
	return hasAdapterSignal(ev)
}

// looksLikePipeline reports DSPy/module wiring (registry register or JobRunner construction).
func looksLikePipeline(ev PackageEvidence) bool {
	if ev.PipelineRunnerType && ev.PipelineRegistryParam {
		return true
	}
	if ev.PipelineRegisterExport && ev.PipelineRegistryParam {
		return true
	}
	return ev.PipelineRegisterExport && ev.PipelineModuleMap
}

// looksLikeView reports presentation builders (Build/Render -> local page + JSON models).
func looksLikeView(ev PackageEvidence) bool {
	if looksLikeHTTPServer(ev, false) || ev.EmbedsStatic {
		return false
	}
	if !ev.ViewBuildExport {
		return false
	}
	return ev.JSONTags
}

func hasValidationExport(ev PackageEvidence) bool {
	if ev.ValidationSurface {
		return true
	}
	for _, name := range ev.ExportedFuncs {
		if strings.HasPrefix(name, "Validate") {
			return true
		}
	}
	for _, name := range ev.ExportedMethods {
		if strings.HasSuffix(methodBase(name), "Validate") || strings.HasPrefix(methodBase(name), "Validate") {
			return true
		}
	}
	return false
}

func hasValidationType(ev PackageEvidence) bool {
	for _, name := range ev.ExportedDecls {
		switch name {
		case "Issue", "Report", "Result", "Validation", "ValidationResult", "RefValidation":
			return true
		}
	}
	return false
}

func validationEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.ValidationSurface {
		out = append(out, "validation_surface")
	}
	for _, name := range ev.ExportedFuncs {
		if strings.HasPrefix(name, "Validate") {
			out = append(out, "validate_export")
			break
		}
	}
	for _, name := range ev.ExportedDecls {
		switch name {
		case "Issue", "Report", "Result", "Validation", "ValidationResult", "RefValidation":
			out = append(out, "validation_"+strings.ToLower(name))
		}
	}
	return out
}

func configEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.ConfigSurface {
		out = append(out, "config_surface")
	}
	for _, name := range ev.ExportedFuncs {
		switch name {
		case "Load", "LoadWithOwnership", "LoadStackEnv", "Init":
			out = append(out, "load_export")
		case "Save":
			out = append(out, "save_export")
		}
	}
	if ev.JSONTags {
		out = append(out, "json_tags")
	}
	for _, name := range ev.ExportedDecls {
		switch name {
		case "Config", "Options", "Sections":
			out = append(out, "config_"+strings.ToLower(name))
		}
		if strings.HasSuffix(name, "Config") || strings.HasSuffix(name, "Options") {
			out = append(out, "config_type")
		}
	}
	return append(out, ev.ConfigSigns.evidence()...)
}

// looksLikeLocator reports path-helper packages (root finders, pii/enc mappers, matchers).
func looksLikeLocator(ev PackageEvidence) bool {
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || looksLikeWorker(ev) || looksLikeJobQueue(ev) {
		return false
	}
	if ev.LocatorSurface {
		return true
	}
	return locatorSignalCount(ev) >= 2
}

func locatorSignalCount(ev PackageEvidence) int {
	hits := map[string]struct{}{}
	for _, name := range ev.ExportedFuncs {
		switch name {
		case "Find", "FindProduct", "FindRoot", "MustFind", "Resolve", "ResolveFrom", "InstanceDir", "IsProductRoot", "Split",
			"Root", "ContentRoot", "StaticDir", "InstanceRoot", "ViewerPaths", "SlugFromInstance",
			"PiiToEnc", "EncToPii", "IsUnderPii", "IsEncAge", "PIIAbs", "ResolvePIIAbs", "NormalizePIIRel", "IsProcessExtract", "ClassifyDraftRel",
			"PrefixMatch", "Excluded", "HasSuffixAny", "SkipTimelineArchiveDir":
			hits[name] = struct{}{}
		}
	}
	for _, name := range ev.ExportedMethods {
		base := methodBase(name)
		switch base {
		case "Find", "FindProduct", "FindRoot", "Resolve", "Split", "Root", "PiiToEnc", "EncToPii":
			hits[base] = struct{}{}
		}
	}
	return len(hits)
}

func locatorEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.LocatorSurface {
		out = append(out, "locator_surface")
	}
	for _, name := range ev.ExportedFuncs {
		switch name {
		case "Find", "FindProduct", "FindRoot", "MustFind", "Resolve", "ResolveFrom", "InstanceDir", "IsProductRoot", "Split",
			"Root", "ContentRoot", "StaticDir", "InstanceRoot", "ViewerPaths", "SlugFromInstance",
			"PiiToEnc", "EncToPii", "IsUnderPii", "IsEncAge", "PIIAbs", "ResolvePIIAbs", "NormalizePIIRel", "IsProcessExtract", "ClassifyDraftRel",
			"PrefixMatch", "Excluded", "HasSuffixAny", "SkipTimelineArchiveDir":
			out = append(out, "locator_"+strings.ToLower(name))
		}
	}
	return out
}

// looksLikeCrypto reports encryption packages with an Encrypt+Decrypt pair.
func looksLikeCrypto(ev PackageEvidence) bool {
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || looksLikeWorker(ev) || looksLikeJobQueue(ev) {
		return false
	}
	return hasCryptoPair(ev)
}

func hasCryptoPair(ev PackageEvidence) bool {
	hasEnc, hasDec := false, false
	for _, name := range ev.ExportedFuncs {
		switch name {
		case "Encrypt", "encrypt":
			hasEnc = true
		case "Decrypt", "decrypt":
			hasDec = true
		}
	}
	for _, name := range ev.ExportedMethods {
		switch methodBase(name) {
		case "Encrypt", "encrypt":
			hasEnc = true
		case "Decrypt", "decrypt":
			hasDec = true
		}
	}
	return hasEnc && hasDec
}

func cryptoEvidence(ev PackageEvidence) []string {
	return []string{"encrypt_export", "decrypt_export"}
}

// looksLikePrompt reports instruction-builder packages (many *Instruction exports).
func looksLikePrompt(ev PackageEvidence) bool {
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || looksLikeWorker(ev) || looksLikeJobQueue(ev) {
		return false
	}
	return promptInstructionCount(ev) >= 3
}

func promptInstructionCount(ev PackageEvidence) int {
	n := 0
	for _, name := range ev.ExportedFuncs {
		if strings.HasSuffix(name, "Instruction") || strings.HasSuffix(name, "_instruction") {
			n++
		}
	}
	for _, name := range ev.ExportedMethods {
		base := methodBase(name)
		if strings.HasSuffix(base, "Instruction") || strings.HasSuffix(base, "_instruction") {
			n++
		}
	}
	return n
}

func promptEvidence(ev PackageEvidence) []string {
	return []string{"prompt_instruction_exports"}
}

// looksLikeContainer reports dependency containers. A Go package qualifies by
// structure: it keeps a DI framework container it creates, or it exports a
// named service bag beside a lifecycle function. A TypeScript or Python
// package is a module singleton: it binds a container-named instance at
// module level, or exports an accessor named for one in Python, beside a
// lifecycle function. Any other language starts from a container-named type
// that imports two first-party packages.
func looksLikeContainer(ev PackageEvidence, internalOut int) bool {
	if ev.HasMain || ev.EmbedsStatic || looksLikeHTTPServer(ev, false) || (ev.ImportsGRPC && ev.GRPCServerIdent) {
		return false
	}
	switch ev.Language {
	case LangGo:
		return hasGoContainerShape(ev)
	case LangTypeScript:
		return hasTSContainerShape(ev)
	case LangPython:
		return hasPyContainerShape(ev)
	}
	return internalOut >= 2 && hasContainerType(ev) && hasContainerLifecycle(ev)
}

func hasGoContainerShape(ev PackageEvidence) bool {
	return ev.HoldsDIContainer || hasServiceBag(ev)
}

// hasServiceBag reports a named service bag with a lifecycle function, such as
// Init or New, or New followed by the bag's name.
func hasServiceBag(ev PackageEvidence) bool {
	if len(ev.ServiceBagTypes) == 0 {
		return false
	}
	if hasContainerLifecycle(ev) {
		return true
	}
	for _, bag := range ev.ServiceBagTypes {
		for _, fn := range ev.ExportedFuncs {
			if fn == constructorNew+bag {
				return true
			}
		}
	}
	return false
}

func hasContainerType(ev PackageEvidence) bool {
	for _, name := range ev.ExportedDecls {
		if isContainerTypeName(name) {
			return true
		}
	}
	return false
}

func hasContainerLifecycle(ev PackageEvidence) bool {
	check := func(name string) bool {
		switch name {
		case "Init", "New", "Default", "SetDefault", "Shutdown", "Start", "Boot", "Bootstrap",
			"init", "new", "default", "set_default", "shutdown", "start", "boot", "bootstrap":
			return true
		}
		return false
	}
	for _, name := range ev.ExportedFuncs {
		if check(name) {
			return true
		}
	}
	for _, name := range ev.ExportedMethods {
		if check(methodBase(name)) {
			return true
		}
	}
	return false
}

func containerEvidence(ev PackageEvidence) []string {
	if ev.Language == LangGo {
		var evidence []string
		if ev.HoldsDIContainer {
			evidence = append(evidence, "di_framework_holder")
		}
		if hasServiceBag(ev) {
			evidence = append(evidence, "service_bag")
		}
		return evidence
	}
	if ev.Language == LangTypeScript || ev.Language == LangPython {
		return []string{"container_binding", "container_lifecycle"}
	}
	evidence := []string{"container_hub"}
	if hasContainerType(ev) {
		evidence = append(evidence, "container_type")
	}
	if hasContainerLifecycle(ev) {
		evidence = append(evidence, "container_lifecycle")
	}
	return evidence
}

func workerEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.JobHandlerImpl {
		out = append(out, "job_handler_impl")
	}
	if ev.JobTaskDecorator {
		out = append(out, "job_task_decorator")
	}
	if ev.JobRegisterCall {
		out = append(out, "job_register_call")
	}
	return out
}

func queueEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.JobRegisterExport {
		out = append(out, "job_register_export")
	}
	if ev.JobRegisterCall {
		out = append(out, "job_register_call")
	}
	if ev.JobEnqueueExport {
		out = append(out, "job_enqueue_export")
	}
	if ev.JobRunLoop {
		out = append(out, "job_run_loop")
	}
	if ev.ImportsJobFramework {
		out = append(out, "imports_job_framework")
	}
	return out
}

func ingestEvidence(ev PackageEvidence) []string {
	out := []string{"ingest_sync_export"}
	if ev.IngestIndexOps {
		out = append(out, "ingest_index_ops")
	}
	if ev.IngestWatch {
		out = append(out, "ingest_watch")
	}
	return out
}

func cliEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.CLIDispatchExport {
		out = append(out, "cli_dispatch_export")
	}
	if ev.CLIFlagParse {
		out = append(out, "cli_flag_parse")
	}
	if ev.CLISubcommand {
		out = append(out, "cli_subcommand")
	}
	if ev.ImportsCLIFramework {
		out = append(out, "imports_cli_framework")
	}
	return append(out, ev.CommandSigns.evidence()...)
}

func adapterEvidence(ev PackageEvidence) []string {
	out := []string{"not_server"}
	if ev.ImportsNetHTTP {
		out = append(out, "imports_net_http")
	}
	if ev.ImportsExternalDriver {
		out = append(out, "imports_external_driver")
	}
	if exportsClientSurface(ev) {
		out = append(out, "exports_client_surface")
	}
	if ev.ClientConstructor {
		out = append(out, "client_constructor")
	}
	return append(out, ev.AdapterSigns.evidence()...)
}

func pipelineEvidence(ev PackageEvidence) []string {
	out := []string{}
	if ev.PipelineRegisterExport {
		out = append(out, "pipeline_register_export")
	}
	if ev.PipelineRegistryParam {
		out = append(out, "pipeline_registry_param")
	}
	if ev.PipelineModuleMap {
		out = append(out, "pipeline_module_map")
	}
	if ev.PipelineRunnerType {
		out = append(out, "pipeline_runner_type")
	}
	return out
}

func viewEvidence(ev PackageEvidence) []string {
	out := []string{"view_build_export"}
	if ev.JSONTags {
		out = append(out, "json_tags")
	}
	return out
}

// looksLikeExport reports file-export surfaces (Export/Marshal exports plus file writes).
func looksLikeExport(ev PackageEvidence) bool {
	if looksLikeHTTPServer(ev, false) || ev.EmbedsStatic {
		return false
	}
	if !ev.ExportSurface {
		return false
	}
	return ev.ExportFileWrite
}

func exportEvidence(ev PackageEvidence) []string {
	return []string{"export_surface", "export_file_write"}
}

func exportsClientSurface(ev PackageEvidence) bool {
	for _, name := range ev.ExportedDecls {
		if name == "Client" || strings.HasSuffix(name, "Client") {
			return true
		}
	}
	for _, name := range ev.ExportedFuncs {
		if name == "New" || strings.HasPrefix(name, "New") {
			return true
		}
	}
	return false
}

func methodBase(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

func countInternalImports(path string, graph map[string][]string) int {
	want := normalizePath(path)
	_, wantPath := SplitPackageKey(want)
	if wantPath == "" {
		wantPath = want
	}
	for key, outs := range graph {
		keyNorm := normalizePath(strings.TrimPrefix(key, "./"))
		_, keyPath := SplitPackageKey(keyNorm)
		if keyPath == "" {
			keyPath = keyNorm
		}
		if keyNorm != want && keyPath != wantPath {
			continue
		}
		n := 0
		for _, out := range outs {
			if strings.TrimSpace(out) != "" {
				n++
			}
		}
		return n
	}
	return 0
}

func labelEdges(graph map[string][]string, byPath map[string]RoleNode) []RoleEdge {
	var edges []RoleEdge
	for from, tos := range graph {
		fromPath := normalizePath(strings.TrimPrefix(from, "./"))
		fromNode, okFrom := byPath[fromPath]
		if !okFrom {
			continue
		}
		for _, to := range tos {
			toPath := normalizePath(strings.TrimPrefix(to, "./"))
			toNode, okTo := byPath[toPath]
			if !okTo {
				continue
			}
			kind := EdgeImports
			switch {
			case toNode.Role == RoleDTO:
				kind = EdgeFillsDTO
			case toNode.Role == RoleExecRunner:
				kind = EdgeUsesRunner
			case toNode.Role == RoleConfig:
				kind = EdgeReadsConfig
			case fromNode.Role == RoleHTTPSurface && (toNode.Role == RoleAggregator || toNode.Role == RoleAdapter):
				kind = EdgeServesServer
			case fromNode.Role == RoleAggregator:
				kind = EdgeComposes
			case fromNode.Role == RoleEntrypoint && toNode.Role == RoleHTTPSurface:
				kind = EdgeServesServer
			}
			edges = append(edges, RoleEdge{From: fromPath, To: toPath, Kind: kind})
		}
	}
	return edges
}

func revisitNodes(nodes []RoleNode, edges []RoleEdge, byPath map[string]RoleNode) []RoleNode {
	importersOf := map[string]map[string]struct{}{}
	for _, e := range edges {
		to := byPath[e.To]
		if to.Role != RoleDTO && e.Kind != EdgeFillsDTO {
			continue
		}
		if importersOf[e.To] == nil {
			importersOf[e.To] = map[string]struct{}{}
		}
		importersOf[e.To][e.From] = struct{}{}
	}
	out := make([]RoleNode, len(nodes))
	copy(out, nodes)
	for i := range out {
		n := &out[i]
		if n.Role != RoleDTO {
			continue
		}
		if len(importersOf[n.Path]) >= 2 {
			n.Evidence = appendUnique(n.Evidence, "shared_dto_multi_importer")
		}
	}
	return out
}

func appendUnique(list []string, item string) []string {
	for _, v := range list {
		if v == item {
			return list
		}
	}
	return append(list, item)
}

// FormatRoleTopologyMarkdown renders a compact role map for LLMs.
func FormatRoleTopologyMarkdown(topo RoleTopology) string {
	var b strings.Builder
	b.WriteString("# Observed package roles\n\n")
	b.WriteString("Roles come from AST, imports, and interfaces. Folder names are not evidence.\n")
	b.WriteString("Use this topology before clustering. Do not invent ownership from path words.\n\n")
	for _, n := range topo.Packages {
		display := "./" + strings.TrimPrefix(n.Path, "./")
		fmt.Fprintf(&b, "## %s\n", display)
		fmt.Fprintf(&b, "- role: %s\n", n.Role)
		fmt.Fprintf(&b, "- confidence: %.2f\n", n.Confidence)
		if n.CandidateRole != "" && n.Role == RoleUnknown {
			fmt.Fprintf(&b, "- candidate_role: %s\n", n.CandidateRole)
		}
		fmt.Fprintf(&b, "- inspected_stage: %d\n", n.InspectedStage)
		if len(n.Modifiers) > 0 {
			fmt.Fprintf(&b, "- modifiers: %s\n", strings.Join(n.Modifiers, ", "))
		}
		if len(n.Evidence) > 0 {
			fmt.Fprintf(&b, "- evidence: %s\n", strings.Join(n.Evidence, ", "))
		}
		b.WriteByte('\n')
	}
	if len(topo.Edges) > 0 {
		b.WriteString("## Edges\n\n")
		for _, e := range topo.Edges {
			fmt.Fprintf(&b, "- %s -> %s (%s)\n", e.From, e.To, e.Kind)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// WritePackageRolesFile builds roles from modules and writes package_roles.yaml.
func WritePackageRolesFile(repoRoot string, modules []gorepo.Module, outPath string, importGraph map[string][]string) error {
	out := strings.TrimSpace(outPath)
	if out == "" {
		return terrors.New(terrors.CodeInvalid, "sourceindex.WritePackageRolesFile", "out path empty")
	}
	idx, err := BuildInModules(repoRoot, modules)
	if err != nil {
		return err
	}
	topo := BuildRoleTopology(idx, importGraph)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.WritePackageRolesFile", "mkdir roles dir").
			With("path", out)
	}
	data, err := yaml.Marshal(topo)
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInternal, "sourceindex.WritePackageRolesFile", "marshal roles").
			With("path", out)
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.WritePackageRolesFile", "write roles file").
			With("path", out)
	}
	return nil
}

// WritePackageRolesMarkdownFile writes the markdown companion next to the YAML roles file.
func WritePackageRolesMarkdownFile(repoRoot string, modules []gorepo.Module, outPath string, importGraph map[string][]string) error {
	out := strings.TrimSpace(outPath)
	if out == "" {
		return terrors.New(terrors.CodeInvalid, "sourceindex.WritePackageRolesMarkdownFile", "out path empty")
	}
	idx, err := BuildInModules(repoRoot, modules)
	if err != nil {
		return err
	}
	topo := BuildRoleTopology(idx, importGraph)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.WritePackageRolesMarkdownFile", "mkdir").
			With("path", out)
	}
	return os.WriteFile(out, []byte(FormatRoleTopologyMarkdown(topo)), 0o644)
}
