package sourceindex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

type npmPackageJSON struct {
	Name string          `json:"name"`
	Bin  json.RawMessage `json:"bin"`
}

// ReadNPMPackageName returns package.json "name" for dir, or empty if missing.
func ReadNPMPackageName(dir string) (string, error) {
	//nolint:gosec // G304: dir is a harvest walk path; basename is the fixed package.json.
	raw, err := os.ReadFile(filepath.Join(filepath.Clean(dir), "package.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.ReadNPMPackageName", "read").
			With("dir", dir)
	}
	var meta npmPackageJSON
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "", terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.ReadNPMPackageName", "parse").
			With("dir", dir)
	}
	return strings.TrimSpace(meta.Name), nil
}

// ReadNPMBin returns the files package.json "bin" names in dir, relative to
// dir. The bin field may be one path or a map from command name to path. A
// missing package.json or bin returns none.
func ReadNPMBin(dir string) ([]string, error) {
	const op = "sourceindex.ReadNPMBin"
	//nolint:gosec // G304: dir is a harvest root; basename is the fixed package.json.
	raw, err := os.ReadFile(filepath.Join(filepath.Clean(dir), "package.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, terrors.Wrap(err, terrors.CodeUnavailable, op, "read").With("dir", dir)
	}
	var meta npmPackageJSON
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, terrors.Wrap(err, terrors.CodeInvalid, op, "parse").With("dir", dir)
	}
	if len(meta.Bin) == 0 {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(meta.Bin, &one); err == nil {
		return []string{one}, nil
	}
	var named map[string]string
	if err := json.Unmarshal(meta.Bin, &named); err != nil {
		return nil, nil //nolint:nilerr // a bin that is neither a path nor a map names no file.
	}
	out := make([]string, 0, len(named))
	for _, path := range named {
		out = append(out, path)
	}
	sort.Strings(out)
	return out, nil
}

// ReadNPMPackageNameUp returns the nearest package.json "name" from dir up to stopAt.
func ReadNPMPackageNameUp(dir, stopAt string) (string, error) {
	cur := filepath.Clean(dir)
	stop := filepath.Clean(stopAt)
	for {
		name, err := ReadNPMPackageName(cur)
		if err != nil {
			return "", err
		}
		if name != "" {
			return name, nil
		}
		if cur == stop {
			return "", nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", nil
		}
		if rel, err := filepath.Rel(stop, parent); err != nil || strings.HasPrefix(rel, "..") {
			return "", nil
		}
		cur = parent
	}
}

// NPMImportTop returns the package name an import specifier belongs to.
// Scoped names keep @scope/name; relative specifiers return empty.
func NPMImportTop(spec string) string {
	spec = strings.TrimSpace(unquoteTSString(spec))
	if spec == "" || strings.HasPrefix(spec, ".") {
		return ""
	}
	if strings.HasPrefix(spec, "@") {
		parts := strings.SplitN(spec, "/", 3)
		if len(parts) >= 2 {
			return parts[0] + "/" + parts[1]
		}
		return spec
	}
	if i := strings.IndexByte(spec, '/'); i >= 0 {
		return spec[:i]
	}
	return spec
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
