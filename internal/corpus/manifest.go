// Package corpus measures typology against pinned public repositories and
// compares each result with a stored baseline, so a change to a recogniser
// shows which wrong-way edges it adds or removes before it is released.
package corpus

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// Pattern names the wiring pattern a corpus repository was chosen to show.
type Pattern string

// Patterns a corpus repository may show.
const (
	PatternAccessor  Pattern = "accessor"
	PatternFramework Pattern = "framework"
	PatternInjection Pattern = "injection"
	PatternLarge     Pattern = "large"
	// PatternContract marks a repository chosen for generated API contract
	// code, such as protobuf and gRPC stubs, rather than for its wiring.
	PatternContract Pattern = "contract"
)

// Repo is one pinned public repository in the corpus.
type Repo struct {
	// Name is the stable id used for the cache folder and the baseline file.
	Name string `yaml:"name"`
	// URL is the https clone URL.
	URL string `yaml:"url"`
	// Commit is the full 40-character commit the repository is pinned to.
	Commit string `yaml:"commit"`
	// Licence is the SPDX id of the repository's licence.
	Licence string `yaml:"licence"`
	// Pattern is the wiring pattern the repository was chosen to show.
	Pattern Pattern `yaml:"pattern"`
	// Reason says where the pattern shows in the repository.
	Reason string `yaml:"reason"`
	// Modules is the repository-relative Go module scope, for repositories
	// with a go.work file or several modules. Empty means the root module.
	// It scopes Go modules only, so other languages leave it empty.
	Modules []string `yaml:"modules,omitempty"`
}

// Manifest is the corpus file for one language.
type Manifest struct {
	Repos []Repo `yaml:"repos"`
}

var (
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// LoadManifest reads and checks a corpus manifest.
func LoadManifest(path string) (Manifest, error) {
	const op = "corpus.LoadManifest"
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the corpus manifest the caller names.
	if err != nil {
		return Manifest{}, terrors.Wrap(err, terrors.CodeNotFound, op, "read manifest").With("path", path)
	}
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return Manifest{}, terrors.Wrap(err, terrors.CodeInvalid, op, "parse manifest").With("path", path)
	}
	if err := m.check(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// Language is one corpus list. Name comes from the file name, so
// typescript.yaml is the "typescript" list and its baselines live in
// baselines/typescript/.
type Language struct {
	Name     string
	Manifest Manifest
}

// LoadManifests reads and checks every <language>.yaml in dir, sorted by
// language name.
func LoadManifests(dir string) ([]Language, error) {
	const op = "corpus.LoadManifests"
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInvalid, op, "list manifests").With("dir", dir)
	}
	if len(paths) == 0 {
		return nil, terrors.New(terrors.CodeNotFound, op, "no corpus manifests").With("dir", dir)
	}
	sort.Strings(paths)
	langs := make([]Language, 0, len(paths))
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".yaml")
		if !namePattern.MatchString(name) {
			return nil, terrors.New(terrors.CodeInvalid, op, "manifest name must be lowercase letters, digits and hyphens").
				With("path", path)
		}
		m, err := LoadManifest(path)
		if err != nil {
			return nil, err
		}
		langs = append(langs, Language{Name: name, Manifest: m})
	}
	return langs, nil
}

func (m Manifest) check() error {
	const op = "corpus.Manifest.check"
	if len(m.Repos) == 0 {
		return terrors.New(terrors.CodeInvalid, op, "manifest lists no repositories")
	}
	seen := map[string]bool{}
	for _, r := range m.Repos {
		if err := r.check(); err != nil {
			return err
		}
		if seen[r.Name] {
			return terrors.New(terrors.CodeInvalid, op, "duplicate repository name").With("name", r.Name)
		}
		seen[r.Name] = true
	}
	return nil
}

func (r Repo) check() error {
	const op = "corpus.Repo.check"
	switch {
	case !namePattern.MatchString(r.Name):
		return terrors.New(terrors.CodeInvalid, op, "name must be lowercase letters, digits and hyphens").With("name", r.Name)
	case !strings.HasPrefix(r.URL, "https://"):
		return terrors.New(terrors.CodeInvalid, op, "url must use https").With("name", r.Name)
	case !commitPattern.MatchString(r.Commit):
		return terrors.New(terrors.CodeInvalid, op, "commit must be a full 40-character sha").With("name", r.Name)
	case strings.TrimSpace(r.Licence) == "":
		return terrors.New(terrors.CodeInvalid, op, "licence is required").With("name", r.Name)
	case strings.TrimSpace(r.Reason) == "":
		return terrors.New(terrors.CodeInvalid, op, "reason is required").With("name", r.Name)
	}
	switch r.Pattern {
	case PatternAccessor, PatternFramework, PatternInjection, PatternLarge, PatternContract:
		return nil
	default:
		return terrors.New(terrors.CodeInvalid, op, "unknown pattern").
			With("name", r.Name).With("pattern", string(r.Pattern))
	}
}
