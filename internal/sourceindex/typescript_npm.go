package sourceindex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

type npmPackageJSON struct {
	Name string `json:"name"`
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
