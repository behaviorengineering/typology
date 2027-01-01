package sourceindex_test

import (
	"strings"
	"testing"
)

// A Go package is a cli when building commands is part of its work, not when
// it imports a command-line library and calls something named Execute.
func TestShape_goCommandSigns(t *testing.T) {
	t.Parallel()
	const cobra = "import \"github.com/spf13/cobra\"\n\n"
	const build = "func New() *cobra.Command {\n\treturn &cobra.Command{Use: \"x\"}\n}\n"
	const starts = "import \"os/exec\"\n\ntype Mill struct{}\n\n"
	const command = "func (*Mill) Run(args []string) int { exec.Command(args[0]).Run(); return 0 }\n"
	long := "\nfunc sum(n int) int {\n" + strings.Repeat("\tn++\n", 60) + "\treturn n\n}\n"
	for name, tc := range map[string]struct {
		src       string
		role      string
		candidate string
	}{
		"builds":             {cobra + build, "cli", ""},
		"package value":      {cobra + "var root = &cobra.Command{Use: \"x\"}\n", "cli", ""},
		"starts app":         {"import \"gopkg.in/alecthomas/kingpin.v2\"\n\nfunc New() { kingpin.New(\"a\", \"b\") }\n", "cli", ""},
		"run method":         {"type Mill struct{}\n\nfunc (*Mill) Run(args []string) int { return 0 }\n", "cli", ""},
		"run starts program": {starts + command, "cli", ""},
		"run starts, small":  {starts + command + long, "unknown", "cli"},
		"runner":             {starts + "func (*Mill) Run(name string) error { return exec.Command(name).Run() }\n", "exec_runner", ""},
		"small share":        {cobra + build + long, "unknown", "cli"},
		"template":           {cobra + "func Fill(c *cobra.Command, t interface{ Execute() }) { t.Execute() }\n", "unknown", ""},
		"own command":        {"type Command struct{}\n\nfunc New() *Command { return &Command{} }\n", "unknown", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := goPackageNode(t, tc.src)
			if n.Role != tc.role || n.CandidateRole != tc.candidate {
				t.Errorf("role = %q, candidate = %q, want %q and %q; evidence %v", n.Role, n.CandidateRole, tc.role, tc.candidate, n.Evidence)
			}
		})
	}
}
