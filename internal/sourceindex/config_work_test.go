package sourceindex_test

import (
	"strings"
	"testing"
)

// A Go package is config when reading settings is most of its work, not when
// it exports a function named Load beside a type named Options.
func TestShape_goConfigSigns(t *testing.T) {
	t.Parallel()
	const options = "type Options struct {\n\tPort string `yaml:\"port\"`\n}\n\n"
	const fromEnv = "func Load() Options {\n\treturn Options{Port: os.Getenv(\"PORT\")}\n}\n"
	const fromFile = "func Load(p string) (*Options, error) {\n\tb, err := os.ReadFile(p)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\to := &Options{}\n\treturn o, yaml.Unmarshal(b, o)\n}\n"
	long := "\nfunc sum(n int) int {\n" + strings.Repeat("\tn++\n", 60) + "\treturn n\n}\n"
	for name, tc := range map[string]struct {
		src       string
		role      string
		candidate string
	}{
		"environment":    {"import \"os\"\n\n" + options + fromEnv, "config", ""},
		"decoded file":   {"import (\n\t\"os\"\n\n\t\"gopkg.in/yaml.v3\"\n)\n\n" + options + fromFile, "config", ""},
		"library":        {"import \"github.com/spf13/viper\"\n\n" + options + "func Load() (o Options, err error) {\n\terr = viper.Unmarshal(&o)\n\treturn o, err\n}\n", "config", ""},
		"flag set":       {"import \"flag\"\n\n" + options + "func (o *Options) Register(f *flag.FlagSet) {\n\tf.StringVar(&o.Port, \"port\", \"\", \"\")\n}\n\nfunc Load() Options { return Options{} }\n", "config", ""},
		"nested record":  {"import \"os\"\n\n" + options + "type Config struct{ Inner *Options }\n\nfunc Load() Config {\n\treturn Config{Inner: &Options{Port: os.Getenv(\"PORT\")}}\n}\n", "config", ""},
		"small share":    {"import \"os\"\n\n" + options + fromEnv + long, "unknown", "config"},
		"reads nothing":  {options + "func Load() Options { return Options{} }\n", "unknown", ""},
		"file undecoded": {"import \"os\"\n\n" + options + "func Load(p string) ([]byte, error) { return os.ReadFile(p) }\n", "unknown", ""},
		"local os":       {"type env struct{}\n\nfunc (env) Getenv(string) string { return \"\" }\n\n" + options + "func Load(os env) Options { return Options{Port: os.Getenv(\"PORT\")} }\n", "unknown", ""},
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
