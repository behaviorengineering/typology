package symbols

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/sourceindex"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// BuildOptions configures a symbol harvest (repo root only; TypeScript roots are discovered).
type BuildOptions struct {
	RepoRoot string
	// Modules and Module are reserved for catalog-scoped harvest; unused until a consumer passes scope.
	Modules []string
	Module  string
}

// Build harvests TypeScript symbol facts under RepoRoot.
func Build(opts BuildOptions) (Graph, error) {
	repo := strings.TrimSpace(opts.RepoRoot)
	if repo == "" {
		return Graph{}, terrors.New(terrors.CodeInvalid, "symbols.Build", "repo root empty")
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return Graph{}, terrors.Wrap(err, terrors.CodeInvalid, "symbols.Build", "abs repo").
			With("repo", repo)
	}
	_ = opts.Modules
	_ = opts.Module
	raw, err := sourceindex.CollectTypeScriptSymbolFacts(absRepo)
	if err != nil {
		return Graph{}, terrors.Wrap(err, terrors.CodeUnavailable, "symbols.Build", "harvest").
			With("repo", absRepo)
	}
	facts := make([]Fact, 0, len(raw))
	for _, f := range raw {
		facts = append(facts, Fact{
			Package:    f.Package,
			File:       f.File,
			Line:       f.Line,
			Kind:       f.Kind,
			Confidence: f.Confidence,
			Identifier: f.Identifier,
			Object:     f.Object,
			Member:     f.Member,
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if facts[i].Package != facts[j].Package {
			return facts[i].Package < facts[j].Package
		}
		if facts[i].File != facts[j].File {
			return facts[i].File < facts[j].File
		}
		if facts[i].Line != facts[j].Line {
			return facts[i].Line < facts[j].Line
		}
		return facts[i].Kind < facts[j].Kind
	})
	if len(facts) == 0 {
		return Graph{}, terrors.New(terrors.CodeFailedPrecondition, "symbols.Build",
			"no TypeScript symbol facts harvested")
	}
	return Graph{Facts: facts}, nil
}

// DefaultPath returns the default JSON path under a repo root.
func DefaultPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(DefaultRel))
}

// WriteJSON writes g as indented JSON (with trailing newline) to path.
func WriteJSON(path string, g Graph) error {
	out := strings.TrimSpace(path)
	if out == "" {
		return terrors.New(terrors.CodeInvalid, "symbols.WriteJSON", "path empty")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "symbols.WriteJSON", "mkdir").
			With("path", out)
	}
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return terrors.Wrap(err, terrors.CodeInternal, "symbols.WriteJSON", "marshal")
	}
	data = append(data, '\n')
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return terrors.Wrap(err, terrors.CodeUnavailable, "symbols.WriteJSON", "write").
			With("path", out)
	}
	return nil
}
