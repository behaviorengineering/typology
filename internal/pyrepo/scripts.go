package pyrepo

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// ScriptModules lists the modules a project's pyproject.toml declares as
// commands, such as shop.main for `shop = "shop.main:run"`. It reads the
// standard [project.scripts] and [project.gui-scripts] tables and Poetry's
// own. A missing or malformed file declares none.
func ScriptModules(projectRoot string) []string {
	raw, err := os.ReadFile(filepath.Join(projectRoot, "pyproject.toml")) // #nosec G304 -- fixed file name in a scanned project folder
	if err != nil {
		return nil
	}
	var doc struct {
		Project struct {
			Scripts    map[string]any `toml:"scripts"`
			GUIScripts map[string]any `toml:"gui-scripts"`
		} `toml:"project"`
		Tool struct {
			Poetry struct {
				Scripts map[string]any `toml:"scripts"`
			} `toml:"poetry"`
		} `toml:"tool"`
	}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, table := range []map[string]any{doc.Project.Scripts, doc.Project.GUIScripts, doc.Tool.Poetry.Scripts} {
		for _, v := range table {
			// Poetry also takes a table here, for a file it only copies.
			target, ok := v.(string)
			if !ok {
				continue
			}
			mod, _, _ := strings.Cut(target, ":")
			mod = strings.TrimSpace(mod)
			if _, dup := seen[mod]; dup || mod == "" {
				continue
			}
			seen[mod] = struct{}{}
			out = append(out, mod)
		}
	}
	sort.Strings(out)
	return out
}
