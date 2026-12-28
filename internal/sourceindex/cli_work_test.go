package sourceindex_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/discover"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// A Go package is a cli when building commands is part of its work, not when
// it imports a command-line library and calls something named Execute.
func TestShape_goCommandSigns(t *testing.T) {
	t.Parallel()
	const cobra = "import \"github.com/spf13/cobra\"\n\n"
	const build = "func New() *cobra.Command {\n\treturn &cobra.Command{Use: \"x\"}\n}\n"
	long := "\nfunc sum(n int) int {\n" + strings.Repeat("\tn++\n", 60) + "\treturn n\n}\n"
	for name, tc := range map[string]struct {
		src       string
		role      string
		candidate string
	}{
		"builds":        {cobra + build, "cli", ""},
		"package value": {cobra + "var root = &cobra.Command{Use: \"x\"}\n", "cli", ""},
		"starts app":    {"import \"gopkg.in/alecthomas/kingpin.v2\"\n\nfunc New() { kingpin.New(\"a\", \"b\") }\n", "cli", ""},
		"run method":    {"type Mill struct{}\n\nfunc (*Mill) Run(args []string) int { return 0 }\n", "cli", ""},
		"small share":   {cobra + build + long, "unknown", "cli"},
		"template":      {cobra + "func Fill(c *cobra.Command, t interface{ Execute() }) { t.Execute() }\n", "unknown", ""},
		"own command":   {"type Command struct{}\n\nfunc New() *Command { return &Command{} }\n", "unknown", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mustWriteTS(t, filepath.Join(root, "go.mod"), "module example.com/mill\n\ngo 1.22\n")
			mustWriteTS(t, filepath.Join(root, "pkg", "pkg.go"), "package pkg\n\n"+tc.src)
			idx, err := sourceindex.Build(root)
			if err != nil {
				t.Fatal(err)
			}
			graph, err := discover.ImportGraph(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range sourceindex.BuildRoleTopology(idx, graph).Packages {
				if n.Path != "pkg" {
					continue
				}
				if n.Role != tc.role || n.CandidateRole != tc.candidate {
					t.Errorf("role = %q, candidate = %q, want %q and %q; evidence %v", n.Role, n.CandidateRole, tc.role, tc.candidate, n.Evidence)
				}
				return
			}
			t.Error("package missing")
		})
	}
}
