package tsrepo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// maxExtendsDepth bounds an extends chain, so a cycle or a deep chain stops.
const maxExtendsDepth = 16

// PathAliases is the import mapping one tsconfig gives a TypeScript file:
// its baseUrl and its paths, after following extends inside the repository.
type PathAliases struct {
	// BaseURL is the absolute baseUrl folder, or "" when no config in the
	// chain sets one.
	BaseURL string
	// PathsBase is the absolute folder that paths targets resolve against:
	// BaseURL when set, otherwise the folder of the config that declared paths.
	PathsBase string
	// Paths maps each pattern, such as "@app/*", to its targets in order.
	Paths map[string][]string
}

// Empty reports whether the config maps no imports.
func (a PathAliases) Empty() bool {
	return a.BaseURL == "" && len(a.Paths) == 0
}

// Match returns the targets for spec from the paths pattern TypeScript
// would pick: an exact pattern first, otherwise the wildcard pattern with
// the longest prefix. Each target has its "*" replaced by the text the
// pattern's "*" matched, and is an absolute path under PathsBase.
func (a PathAliases) Match(spec string) ([]string, bool) {
	best, bestPrefix, star := "", -1, ""
	for pattern := range a.Paths {
		if pattern == spec {
			best, star = pattern, ""
			bestPrefix = len(pattern) + 1
			break
		}
		prefix, suffix, ok := strings.Cut(pattern, "*")
		if !ok || len(prefix) <= bestPrefix {
			continue
		}
		if len(spec) >= len(prefix)+len(suffix) && strings.HasPrefix(spec, prefix) && strings.HasSuffix(spec, suffix) {
			best, bestPrefix, star = pattern, len(prefix), spec[len(prefix):len(spec)-len(suffix)]
		}
	}
	if bestPrefix < 0 {
		return nil, false
	}
	out := make([]string, 0, len(a.Paths[best]))
	for _, t := range a.Paths[best] {
		out = append(out, filepath.Clean(filepath.Join(a.PathsBase, filepath.FromSlash(strings.Replace(t, "*", star, 1)))))
	}
	return out, true
}

type tsconfigFile struct {
	Extends         json.RawMessage `json:"extends"`
	CompilerOptions struct {
		BaseURL *string             `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

// ReadPathAliases reads the tsconfig at path and the configs it extends
// inside repoRoot. A child's baseUrl and paths replace its parent's. An
// extends that names an npm package, or a file outside repoRoot, is not
// read.
func ReadPathAliases(repoRoot, path string) (PathAliases, error) {
	const op = "tsrepo.ReadPathAliases"
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return PathAliases{}, terrors.Wrap(err, terrors.CodeInvalid, op, "abs repo").With("repo", repoRoot)
	}
	var out PathAliases
	haveBase, havePaths := false, false
	cur := path
	for depth := 0; cur != "" && depth < maxExtendsDepth; depth++ {
		cfg, err := readTSConfig(cur)
		if err != nil {
			return PathAliases{}, err
		}
		dir := filepath.Dir(cur)
		if !haveBase && cfg.CompilerOptions.BaseURL != nil {
			out.BaseURL = filepath.Clean(filepath.Join(dir, filepath.FromSlash(*cfg.CompilerOptions.BaseURL)))
			haveBase = true
		}
		if !havePaths && cfg.CompilerOptions.Paths != nil {
			out.Paths = cfg.CompilerOptions.Paths
			out.PathsBase = dir
			havePaths = true
		}
		cur = extendsInRepo(absRepo, dir, cfg.Extends)
	}
	if out.BaseURL != "" {
		out.PathsBase = out.BaseURL
	}
	return out, nil
}

// extendsInRepo returns the file a relative extends names, or "" when
// extends is missing, names an npm package or leaves the repository. With
// an array of extends, the last relative entry wins, as it does in tsc.
func extendsInRepo(absRepo, dir string, raw json.RawMessage) string {
	var names []string
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		names = []string{one}
	} else if err := json.Unmarshal(raw, &names); err != nil {
		return ""
	}
	for i := len(names) - 1; i >= 0; i-- {
		name := names[i]
		if !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../") {
			continue
		}
		target := filepath.Clean(filepath.Join(dir, filepath.FromSlash(name)))
		if !strings.HasSuffix(target, ".json") {
			target += ".json"
		}
		rel, err := filepath.Rel(absRepo, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
		return target
	}
	return ""
}

func readTSConfig(path string) (tsconfigFile, error) {
	const op = "tsrepo.readTSConfig"
	raw, err := os.ReadFile(path) //nolint:gosec // the path is a tsconfig inside the repository being read.
	if err != nil {
		return tsconfigFile{}, terrors.Wrap(err, terrors.CodeNotFound, op, "read tsconfig").With("path", path)
	}
	var cfg tsconfigFile
	if err := json.Unmarshal(StripJSONC(raw), &cfg); err != nil {
		return tsconfigFile{}, terrors.Wrap(err, terrors.CodeInvalid, op, "parse tsconfig").With("path", path)
	}
	return cfg, nil
}

// StripJSONC removes the comments and trailing commas that tsconfig files
// allow, so encoding/json can read them. Text inside strings is kept, so a
// pattern such as "src/*" survives.
func StripJSONC(src []byte) []byte {
	out := make([]byte, 0, len(src))
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '"':
			end := stringEnd(src, i)
			out = append(out, src[i:end]...)
			i = end - 1
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			i--
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			i++
		case c == ',' && closesAfter(src, i+1):
		default:
			out = append(out, c)
		}
	}
	return out
}

// stringEnd returns the index just past the string that opens at start.
func stringEnd(src []byte, start int) int {
	for i := start + 1; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(src)
}

// closesAfter reports whether the next token after from, skipping space and
// comments, closes an object or array: the comma before it is trailing.
func closesAfter(src []byte, from int) bool {
	for i := from; i < len(src); i++ {
		switch c := src[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			i++
		default:
			return c == '}' || c == ']'
		}
	}
	return false
}
