// Package assemblygraph builds a product-neutral package wiring graph for
// assembly-board style viewers: imports, observed roles, role-edge kinds, and
// wrong-way layer marks.
package assemblygraph

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/discover"
	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// DefaultRel is the default JSON path under a repo root (next to other
// tmp/typology evidence).
const DefaultRel = "tmp/typology/assembly-graph.json"

// DefaultBoardsRel is the default directory for --all-slices board JSON files.
const DefaultBoardsRel = "tmp/typology/boards"

// Graph is the portable assembly wiring document.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	// Slice is set when this graph is a catalog slice projection.
	Slice string `json:"slice,omitempty"`
	// Unread counts what the harvest could not read. It is nil when the
	// harvest read everything, and on a slice projection.
	Unread *Unread `json:"unread,omitempty"`
	// TypedLoad reports the typed pass when Build ran one. It stays out of
	// the JSON; each edge carries its own precision.
	TypedLoad *TypedLoad `json:"-"`
}

// Unread counts, over every package, the files the parser rejected and the
// imports that got no cable.
type Unread struct {
	// ParseFailures are files the parser rejected. Their declarations and
	// imports are missing.
	ParseFailures int `json:"parseFailures,omitempty"`
	// SkippedFolderImports point into a folder the reader skips, such as
	// dist or node_modules.
	SkippedFolderImports int `json:"skippedFolderImports,omitempty"`
	// UnresolvedAliasImports look like a tsconfig alias but resolve to no
	// file.
	UnresolvedAliasImports int `json:"unresolvedAliasImports,omitempty"`
	// UnresolvedRelativeImports are relative imports whose target is
	// missing.
	UnresolvedRelativeImports int `json:"unresolvedRelativeImports,omitempty"`
}

// countUnread sums the unread counts of every package, or returns nil when
// they are all zero.
func countUnread(idx sourceindex.Index) *Unread {
	var u Unread
	for _, ev := range idx.Packages {
		u.ParseFailures += ev.ParseFailures
		u.SkippedFolderImports += ev.SkippedFolderImports
		u.UnresolvedAliasImports += ev.UnresolvedAliasImports
		u.UnresolvedRelativeImports += ev.UnresolvedRelativeImports
	}
	if u == (Unread{}) {
		return nil
	}
	return &u
}

// TypedLoad says how many Go packages had their advisory fields checked by
// the type checker, and why the rest kept the syntax result.
type TypedLoad struct {
	Typed     int
	Fallback  map[string]int
	LoadError string
}

// FallbackTotal is the number of packages that kept the syntax result.
func (t TypedLoad) FallbackTotal() int {
	total := 0
	for _, n := range t.Fallback {
		total += n
	}
	return total
}

// BoundaryKind names why a package appears on a slice board without being owned.
const (
	BoundarySlice   = "slice"
	BoundaryLibrary = "library"
	BoundaryUnowned = "unowned"
	// BoundaryExternal marks a framework container outside the repository,
	// which no slice owns and no binding covers.
	BoundaryExternal = "external"
)

// BindingStatus reports whether a boundary cable is allowed by the catalog.
const (
	BindingDeclared = "declared"
	BindingMissing  = "missing"
)

// Node is one package in the wiring graph.
type Node struct {
	ID             string   `json:"id"`
	Path           string   `json:"path"`
	InDegree       int      `json:"inDegree"`
	OutDegree      int      `json:"outDegree"`
	Imports        []string `json:"imports"`
	ImportedBy     []string `json:"importedBy"`
	IsHub          bool     `json:"isHub"`
	IsLeaf         bool     `json:"isLeaf"`
	Role           string   `json:"role,omitempty"`
	RoleConfidence float64  `json:"roleConfidence,omitempty"`
	// CandidateRole is the role typology suspects but did not publish, because
	// the evidence conflicts. Role is then unknown.
	CandidateRole string `json:"candidateRole,omitempty"`
	// NeedsReview marks a package with a CandidateRole and a cable that would
	// be wrong-way if the role were right. A reader of the code should settle
	// the role; the conflicting signs are in Evidence.
	NeedsReview   bool     `json:"needsReview,omitempty"`
	Modifiers     []string `json:"modifiers,omitempty"`
	Layer         int      `json:"layer"`
	Doc           string   `json:"doc,omitempty"`
	Evidence      []string `json:"evidence,omitempty"`
	ExportedDecls []string `json:"exportedDecls,omitempty"`
	ExportedFuncs []string `json:"exportedFuncs,omitempty"`
	// IsBoundary marks a lightweight stub for a package outside the selected slice.
	IsBoundary bool `json:"isBoundary,omitempty"`
	// BoundaryKind is slice, library, unowned or external when IsBoundary is true.
	BoundaryKind string `json:"boundaryKind,omitempty"`
	// OwnerID is the catalog slice or library id that claims this stub, when known.
	OwnerID string `json:"ownerId,omitempty"`
	// External marks a framework container (fx, dig or wire) that lives
	// outside the repository. Slice projection and binding checks leave it
	// alone.
	External bool `json:"external,omitempty"`
}

// Edge is one directed import cable, optionally labeled by role kind.
type Edge struct {
	ID             string `json:"id"`
	Source         string `json:"source"`
	Target         string `json:"target"`
	RoleKind       string `json:"roleKind,omitempty"`
	WrongWay       bool   `json:"wrongWay,omitempty"`
	WrongWayReason string `json:"wrongWayReason,omitempty"`
	// BindingStatus is declared or missing for cables that cross the slice boundary.
	BindingStatus string `json:"bindingStatus,omitempty"`
	// BoundaryKind mirrors the external side of a boundary cable: slice,
	// library, unowned or external.
	BoundaryKind string `json:"boundaryKind,omitempty"`
	// Unclassified marks a cable with the role unknown at either end. Typology
	// cannot tell which way such a cable should run, so it never counts as
	// wrong-way; the board lists it apart instead. One exception: a locator
	// cable into a known container counts even when the importer's role is
	// unknown, because the lookup itself is the finding.
	Unclassified bool `json:"unclassified,omitempty"`
	// Contract marks a cable with a generated contract at either end. Any
	// package may import a contract, and a generator wrote a contract's own
	// imports, so the cable is classified but never counts as wrong-way.
	Contract bool `json:"contract,omitempty"`
	// ContainerCase is locator, root or parameter on a cable into a
	// container, read from the names the importer uses from it.
	ContainerCase string `json:"containerCase,omitempty"`
	// Advisory is whole_runtime on a parameter cable: the importer takes the
	// whole runtime. It is counted apart from wrong-way.
	Advisory string `json:"advisory,omitempty"`
	// AdvisoryFields are the runtime fields a parameter cable reads, sorted.
	AdvisoryFields []string `json:"advisoryFields,omitempty"`
	// Precision is syntax or typed, and says how ContainerCase was read.
	Precision string `json:"precision,omitempty"`
}

// BuildOptions configures an assembly graph harvest.
type BuildOptions struct {
	RepoRoot string
	// Modules is catalog scope.modules (repository-relative).
	Modules []string
	// Module is an optional single-module override (--module).
	Module string
	// Precision is PrecisionTyped to run the type checker for advisory
	// fields. Empty or PrecisionSyntax reads them from the syntax tree only.
	Precision string
}

// Build harvests package evidence and returns an assembly wiring graph.
func Build(opts BuildOptions) (Graph, error) {
	repo := strings.TrimSpace(opts.RepoRoot)
	if repo == "" {
		return Graph{}, terrors.New(terrors.CodeInvalid, "assemblygraph.Build", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Graph{}, terrors.Wrap(err, terrors.CodeInvalid, "assemblygraph.Build", "abs repo").
			With("repo", repo)
	}
	h, err := evidence.Harvest(evidence.HarvestOptions{
		RepoRoot: absRepo,
		Modules:  opts.Modules,
		Module:   strings.TrimSpace(opts.Module),
		Context:  context.Background(),
		Typed:    opts.Precision == PrecisionTyped,
	})
	if err != nil {
		return Graph{}, terrors.Wrap(err, terrors.CodeUnavailable, "assemblygraph.Build", "harvest").
			With("repo", absRepo)
	}
	g := FromHarvest(h)
	if h.Typed != nil {
		g.TypedLoad = &TypedLoad{Typed: h.Typed.Typed, Fallback: h.Typed.Fallback, LoadError: h.Typed.LoadError}
	}
	return g, nil
}

// FromHarvest builds a Graph from an existing evidence harvest (no I/O).
func FromHarvest(h evidence.Result) Graph {
	return fromSummary(discover.BuildGraphSummary(h.Graph), h.Topo, h.Index)
}

// WriteJSON writes g as indented JSON (with trailing newline) to path.
func WriteJSON(path string, g Graph) error {
	out := strings.TrimSpace(path)
	if out == "" {
		return terrors.New(terrors.CodeInvalid, "assemblygraph.WriteJSON", "path empty")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "assemblygraph.WriteJSON", "mkdir").
			With("path", out)
	}
	raw, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInternal, "assemblygraph.WriteJSON", "marshal")
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(out, raw, 0o644); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "assemblygraph.WriteJSON", "write").
			With("path", out)
	}
	return nil
}

// DefaultPath returns the default assembly-graph JSON path under repoRoot.
func DefaultPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(DefaultRel))
}

func fromSummary(summary discover.GraphSummary, topo sourceindex.RoleTopology, idx sourceindex.Index) Graph {
	roleByPath := map[string]sourceindex.RoleNode{}
	for _, n := range topo.Packages {
		for _, k := range pathAliases(n.Path, n.Language) {
			roleByPath[k] = n
		}
	}
	evByPath := map[string]sourceindex.PackageEvidence{}
	for p, ev := range idx.Packages {
		for _, k := range pathAliases(p, ev.Language) {
			evByPath[k] = ev
		}
		for _, k := range pathAliases(ev.Path, ev.Language) {
			evByPath[k] = ev
		}
	}
	kindByPair := map[string]string{}
	for _, e := range topo.Edges {
		froms := pathAliases(e.From, "")
		tos := pathAliases(e.To, "")
		for _, from := range froms {
			for _, to := range tos {
				kindByPair[from+"->"+to] = e.Kind
			}
		}
	}

	paths := make([]string, 0, len(summary.Nodes))
	for p := range summary.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	layerByID := map[string]int{}
	roleByID := map[string]string{}
	containerMod := map[string]bool{}
	evByID := map[string]sourceindex.PackageEvidence{}
	keyByID := map[string]string{}
	nodes := make([]Node, 0, len(paths))
	for _, p := range paths {
		n := summary.Nodes[p]
		id := NormalizeID(p)
		path := folderPath(p)
		role := roleByPath[normPath(p)]
		if role.Path == "" {
			role = roleByPath[path]
		}
		ev := evByPath[normPath(p)]
		if ev.Path == "" {
			ev = evByPath[path]
		}
		roleName := strings.TrimSpace(role.Role)
		if roleName == "" {
			roleName = sourceindex.RoleUnknown
		}
		layer := roleLayer(roleName)
		layerByID[id] = layer
		roleByID[id] = roleName
		containerMod[id] = slices.Contains(role.Modifiers, sourceindex.RoleContainer)
		evByID[id] = ev
		keyByID[id] = normPath(p)
		nodes = append(nodes, Node{
			ID:             id,
			Path:           path,
			InDegree:       n.InDegree,
			OutDegree:      n.OutDegree,
			Imports:        normalizeList(n.Imports),
			ImportedBy:     normalizeList(n.ImportedBy),
			IsHub:          n.IsHub,
			IsLeaf:         n.IsLeaf,
			Role:           roleName,
			RoleConfidence: role.Confidence,
			CandidateRole:  role.CandidateRole,
			Modifiers:      role.Modifiers,
			Layer:          layer,
			Doc:            ev.PackageDoc,
			Evidence:       role.Evidence,
			ExportedDecls:  truncateList(ev.ExportedDecls, 8),
			ExportedFuncs:  truncateList(ev.ExportedFuncs, 8),
		})
	}

	edges := make([]Edge, 0)
	for _, n := range nodes {
		for _, dest := range n.Imports {
			tgtID := NormalizeID(dest)
			kind := kindByPair[n.Path+"->"+folderPath(dest)]
			if kind == "" {
				kind = kindByPair[n.Path+"->"+normPath(dest)]
			}
			ww, reason := wrongWay(roleByID[n.ID], layerByID[n.ID], roleByID[tgtID], layerByID[tgtID])
			contract := isContract(roleByID[n.ID]) || isContract(roleByID[tgtID])
			unclassified := !contract && (isUnknown(roleByID[n.ID]) || isUnknown(roleByID[tgtID]))
			var ce containerEdge
			if roleByID[tgtID] == sourceindex.RoleContainer || isPyEntrypointContainer(roleByID[tgtID], evByID[tgtID], containerMod[tgtID]) {
				ce = judgeContainerEdge(evByID[n.ID], roleByID[n.ID], dest, evByID[tgtID])
			}
			if ce.judged {
				ww, reason = ce.wrongWay && !isUnknown(roleByID[tgtID]) && !contract, ce.reason
				if !ww {
					reason = ""
				}
			}
			edges = append(edges, Edge{
				ID:             n.ID + "__" + tgtID,
				Source:         n.ID,
				Target:         tgtID,
				RoleKind:       kind,
				WrongWay:       ww,
				WrongWayReason: reason,
				Unclassified:   unclassified,
				Contract:       contract,
				ContainerCase:  ce.containerCase,
				Advisory:       ce.advisory,
				AdvisoryFields: ce.advisoryFields,
				Precision:      ce.precision,
			})
		}
	}
	markReviews(nodes, edges)
	markContainerReviews(nodes, evByID)
	nodes, edges = addFrameworkNodes(nodes, edges, evByID, keyByID)
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return Graph{Nodes: nodes, Edges: edges, Unread: countUnread(idx)}
}

// markReviews sets NeedsReview on each suspected dto, server, adapter,
// cli, config or observability with a cable that would be wrong-way if every
// suspicion were right. The rest can wait: settling their role would report
// nothing new.
func markReviews(nodes []Node, edges []Edge) {
	suspect := map[string]int{}
	role := map[string]string{}
	for i, n := range nodes {
		role[n.ID] = n.Role
		if isUnknown(n.Role) && isReviewable(n.CandidateRole) {
			suspect[n.ID] = i
			role[n.ID] = n.CandidateRole
		}
	}
	for _, e := range edges {
		src, srcOK := suspect[e.Source]
		tgt, tgtOK := suspect[e.Target]
		if !srcOK && !tgtOK {
			continue
		}
		from, to := role[e.Source], role[e.Target]
		if ww, _ := wrongWay(from, roleLayer(from), to, roleLayer(to)); !ww {
			continue
		}
		if srcOK {
			nodes[src].NeedsReview = true
		}
		if tgtOK {
			nodes[tgt].NeedsReview = true
		}
	}
}

// markContainerReviews sets NeedsReview on each suspected Go container that
// another package looks services up in. Cables into a container are judged by
// how the importer uses it, not by layer, so markReviews leaves these alone.
func markContainerReviews(nodes []Node, evByID map[string]sourceindex.PackageEvidence) {
	suspect := map[string]int{}
	for i, n := range nodes {
		if isUnknown(n.Role) && n.CandidateRole == sourceindex.RoleContainer && evByID[n.ID].Language == sourceindex.LangGo {
			suspect[n.ID] = i
		}
	}
	for _, n := range nodes {
		for _, dest := range n.Imports {
			id := NormalizeID(dest)
			i, ok := suspect[id]
			if ok && !isContract(n.Role) && judgeContainerEdge(evByID[n.ID], n.Role, dest, evByID[id]).wrongWay {
				nodes[i].NeedsReview = true
			}
		}
	}
}

// isReviewable reports a role typology suspects rather than publishes when a
// package's code does not settle it.
func isReviewable(role string) bool {
	switch role {
	case sourceindex.RoleDTO, sourceindex.RoleHTTPSurface, sourceindex.RoleAdapter, sourceindex.RoleCLI, sourceindex.RoleConfig,
		sourceindex.RoleObservability:
		return true
	}
	return false
}

// roleLayer: lower = outer (may import inward); higher = inner (must not import outer).
func roleLayer(role string) int {
	switch role {
	case sourceindex.RoleEntrypoint, sourceindex.RoleTestSupport:
		// Test support imports production code and nothing imports it back.
		return 0
	case sourceindex.RoleHTTPSurface, sourceindex.RoleContainer, sourceindex.RoleCLI:
		// A command may start a server, so the two sit side by side.
		return 1
	case sourceindex.RoleAggregator, sourceindex.RoleAdapter, sourceindex.RoleExecRunner, sourceindex.RoleUnknown:
		return 2
	case sourceindex.RoleDTO, sourceindex.RoleContract:
		// A contract is drawn beside dto but never judged by layer.
		return 3
	case sourceindex.RoleConfig, sourceindex.RoleObservability:
		return 4
	default:
		return 2
	}
}

func isUnknown(role string) bool {
	return role == sourceindex.RoleUnknown
}

func isContract(role string) bool {
	return role == sourceindex.RoleContract
}

// wrongWay reports a cable that runs outward. A cable with an unknown role at
// either end never counts: its direction cannot be judged. Nor does a cable
// with a generated contract at either end: any package may import a contract,
// and a generator wrote the contract's own imports.
func wrongWay(srcRole string, srcLayer int, tgtRole string, tgtLayer int) (bool, string) {
	if srcRole == "" || tgtRole == "" || isUnknown(srcRole) || isUnknown(tgtRole) || isContract(srcRole) || isContract(tgtRole) {
		return false, ""
	}
	if srcRole == sourceindex.RoleConfig {
		if configMustNotImport(tgtRole) {
			return true, fmt.Sprintf("%s must not import %s", srcRole, tgtRole)
		}
		return false, ""
	}
	if srcLayer > tgtLayer {
		return true, fmt.Sprintf("%s (layer %d) imports outer %s (layer %d)", srcRole, srcLayer, tgtRole, tgtLayer)
	}
	if (srcRole == sourceindex.RoleDTO || srcRole == sourceindex.RoleObservability) &&
		(tgtRole == sourceindex.RoleHTTPSurface || tgtRole == sourceindex.RoleEntrypoint || tgtRole == sourceindex.RoleAggregator || tgtRole == sourceindex.RoleContainer) {
		return true, fmt.Sprintf("%s must not import %s", srcRole, tgtRole)
	}
	return false, ""
}

// configMustNotImport reports whether a config package importing a package
// with this role is wrong-way. Config is judged by what it imports, not by its
// layer: it may read dto, observability, locator and other leaf helpers, but
// not a server, entrypoint, aggregator, container or adapter.
func configMustNotImport(tgtRole string) bool {
	switch tgtRole {
	case sourceindex.RoleHTTPSurface, sourceindex.RoleEntrypoint, sourceindex.RoleAggregator,
		sourceindex.RoleContainer, sourceindex.RoleAdapter:
		return true
	}
	return false
}

// NormalizeID maps a package path to a stable node id (slashes -> __).
func NormalizeID(path string) string {
	s := normPath(path)
	if s == "" || s == "." {
		return "root"
	}
	return strings.ReplaceAll(s, "/", "__")
}

func normPath(path string) string {
	return filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(path), "./"))
}

func folderPath(path string) string {
	path = normPath(path)
	if _, folder := sourceindex.SplitPackageKey(path); folder != "" {
		return folder
	}
	return path
}

func pathAliases(path, language string) []string {
	path = normPath(path)
	out := []string{path}
	seen := map[string]struct{}{path: {}}
	add := func(s string) {
		s = normPath(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	lang, folder := sourceindex.SplitPackageKey(path)
	if folder != "" {
		add(folder)
	}
	if language == "" {
		language = lang
	}
	if language != "" && folder != "" {
		add(language + ":" + folder)
	} else if language != "" && path != "" && !strings.Contains(path, ":") {
		add(language + ":" + path)
	}
	return out
}

func normalizeList(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		s := normPath(p)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func truncateList(items []string, limit int) []string {
	if len(items) == 0 {
		return nil
	}
	if len(items) <= limit {
		res := make([]string, len(items))
		copy(res, items)
		return res
	}
	res := make([]string, limit)
	copy(res, items[:limit])
	return res
}
