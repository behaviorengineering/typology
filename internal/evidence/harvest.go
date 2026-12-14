// Package evidence orchestrates multi-language package harvest for typology CLI.
package evidence

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/discover"
	"github.com/behaviorengineering/typology/internal/gorepo"
	"github.com/behaviorengineering/typology/internal/pyrepo"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/internal/tsrepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// Result is a language-merged package index and role topology.
type Result struct {
	Index    sourceindex.Index
	Topo     sourceindex.RoleTopology
	Graph    map[string][]string
	HasGo    bool
	HasPy    bool
	HasTS    bool
	RepoRoot string
	// Typed reports the typed pass, when HarvestOptions.Typed asked for it.
	Typed *sourceindex.TypedReport
}

// HarvestOptions configures multi-language package harvest.
type HarvestOptions struct {
	RepoRoot string
	// Modules is catalog scope.modules (repository-relative selectors).
	Modules []string
	// Module is an optional single-module override (--module).
	Module string
	// Context cancels a long harvest walk. The CLI and other entrypoints
	// should pass a non-nil context. Nil still means context.Background.
	Context context.Context
	// Typed runs the type checker over the Go modules after the syntax scan,
	// so import fields come from resolved types where it can.
	Typed bool
}

// Harvest builds evidence for all supported languages under RepoRoot.
// Go module selection matches discover: catalog Modules, then Module override.
// When a Go workspace is present but unscoped, Harvest fails closed instead of
// silently returning a Python-only (or empty) graph.
func Harvest(opts HarvestOptions) (Result, error) {
	repo := strings.TrimSpace(opts.RepoRoot)
	if repo == "" {
		return Result{}, terrors.New(terrors.CodeInvalid, "evidence.Harvest", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Result{}, terrors.Wrap(err, terrors.CodeInvalid, "evidence.Harvest", "abs repo").
			With("repo", repo)
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, terrors.Wrap(err, terrors.CodeCanceled, "evidence.Harvest", "canceled")
	}

	listed, listErr := gorepo.Modules(absRepo)
	goModules, goErr := gorepo.ResolveModules(absRepo, opts.Modules, opts.Module)
	if listErr == nil && len(listed) > 0 && goErr != nil {
		return Result{}, goErr
	}
	hasGo := goErr == nil && len(goModules) > 0

	pyRoots, pyErr := pyrepo.FindRoots(absRepo)
	if pyErr != nil {
		return Result{}, pyErr
	}
	hasPy := len(pyRoots) > 0

	tsRoots, tsErr := tsrepo.FindRootsContext(ctx, absRepo)
	if tsErr != nil {
		return Result{}, tsErr
	}
	hasTSRoots := len(tsRoots) > 0

	if !hasGo && !hasPy && !hasTSRoots {
		if goErr != nil {
			return Result{}, goErr
		}
		if listErr != nil {
			return Result{}, listErr
		}
		return Result{}, terrors.New(terrors.CodeFailedPrecondition, "evidence.Harvest",
			"no Go modules, Python project roots, or TypeScript project roots found")
	}

	merged := sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{}}
	mergedGraph := map[string][]string{}
	var typed *sourceindex.TypedReport

	if hasGo {
		if err := ctx.Err(); err != nil {
			return Result{}, terrors.Wrap(err, terrors.CodeCanceled, "evidence.Harvest", "canceled")
		}
		idx, err := sourceindex.BuildInModules(absRepo, goModules)
		if err != nil {
			return Result{}, err
		}
		if opts.Typed {
			var report sourceindex.TypedReport
			idx, report, err = sourceindex.ApplyTypedFields(ctx, idx, absRepo, goModules)
			if err != nil {
				return Result{}, err
			}
			typed = &report
		}
		graph, err := discover.ImportGraphInModules(absRepo, goModules)
		if err != nil {
			return Result{}, err
		}
		idx, graph = sourceindex.WithLanguageKeys(idx, graph)
		mergeIndex(merged, idx)
		mergeGraph(mergedGraph, graph)
	}
	if hasPy {
		if err := ctx.Err(); err != nil {
			return Result{}, terrors.Wrap(err, terrors.CodeCanceled, "evidence.Harvest", "canceled")
		}
		idx, graph, err := sourceindex.BuildPython(absRepo)
		if err != nil {
			return Result{}, err
		}
		if len(idx.Packages) == 0 {
			return Result{}, terrors.New(terrors.CodeFailedPrecondition, "evidence.Harvest",
				"Python project root found but no packages harvested")
		}
		idx, graph = sourceindex.WithLanguageKeys(idx, graph)
		mergeIndex(merged, idx)
		mergeGraph(mergedGraph, graph)
	}
	hasTS := false
	if hasTSRoots {
		if err := ctx.Err(); err != nil {
			return Result{}, terrors.Wrap(err, terrors.CodeCanceled, "evidence.Harvest", "canceled")
		}
		idx, graph, err := sourceindex.BuildTypeScriptContext(ctx, absRepo, tsRoots)
		if err != nil {
			return Result{}, err
		}
		if len(idx.Packages) > 0 {
			hasTS = true
			idx, graph = sourceindex.WithLanguageKeys(idx, graph)
			mergeIndex(merged, idx)
			mergeGraph(mergedGraph, graph)
		}
	}

	if !hasGo && !hasPy && !hasTS {
		return Result{}, terrors.New(terrors.CodeFailedPrecondition, "evidence.Harvest",
			"no Go modules, Python project roots, or TypeScript packages found")
	}

	topo := sourceindex.BuildRoleTopology(merged, mergedGraph)
	return Result{
		Index:    merged,
		Topo:     topo,
		Graph:    mergedGraph,
		HasGo:    hasGo,
		HasPy:    hasPy,
		HasTS:    hasTS,
		RepoRoot: absRepo,
		Typed:    typed,
	}, nil
}

// WriteFiles writes contracts, roles, and RLM context from a harvest result.
func WriteFiles(h Result, contractsOut, rolesOut, rlmContextOut string) error {
	return sourceindex.WriteEvidenceFilesFromHarvest(
		sourceindex.HarvestResult{
			Index:    h.Index,
			Topo:     h.Topo,
			Graph:    h.Graph,
			HasGo:    h.HasGo,
			HasPy:    h.HasPy,
			HasTS:    h.HasTS,
			RepoRoot: h.RepoRoot,
		},
		contractsOut, rolesOut, rlmContextOut,
	)
}

func mergeIndex(dst sourceindex.Index, src sourceindex.Index) {
	for k, v := range src.Packages {
		dst.Packages[k] = v
	}
}

func mergeGraph(dst map[string][]string, src map[string][]string) {
	for from, tos := range src {
		if _, ok := dst[from]; !ok {
			// Keep a package with no first-party imports that src lists.
			dst[from] = nil
		}
		seen := map[string]struct{}{}
		for _, t := range dst[from] {
			seen[t] = struct{}{}
		}
		for _, t := range tos {
			if _, ok := seen[t]; ok {
				continue
			}
			dst[from] = append(dst[from], t)
			seen[t] = struct{}{}
		}
		sort.Strings(dst[from])
	}
}
