package sourceindex_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/discover"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// A Go package is an adapter when its own code reaches another system, not
// when it imports net/http and exports a New function.
func TestShape_goAdapterSigns(t *testing.T) {
	t.Parallel()
	const http = "import \"net/http\"\n\ntype Mill struct{ c *http.Client }\n\nfunc New() *Mill { return &Mill{} }\n\n"
	const send = "func (m *Mill) Send(r *http.Request) (*http.Response, error) { return m.c.Do(r) }\n"
	const answer = "\nfunc (m *Mill) Hook(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(204)\n}\n"
	const again = "\nfunc (m *Mill) Again(r *http.Request) {\n\t_, _ = m.c.Do(r)\n\n\t_, _ = m.c.Do(r)\n}\n"
	long := "\nfunc Sum(n int) int {\n" + strings.Repeat("\tn++\n", 60) + "\treturn n\n}\n"
	for name, tc := range map[string]struct {
		src       string
		role      string // empty means anything but adapter
		candidate string
	}{
		"sends":       {http + send, "adapter", ""},
		"opens":       {"import \"database/sql\"\n\nfunc New(dsn string) (*sql.DB, error) { return sql.Open(\"x\", dsn) }\n", "adapter", ""},
		"queries":     {"import \"database/sql\"\n\ntype Mill struct{ db *sql.DB }\n\nfunc New() *Mill { return nil }\n\nfunc (m *Mill) Drop() { _, _ = m.db.Exec(\"x\", 1) }\n", "adapter", ""},
		"small share": {http + send + long, "unknown", "adapter"},
		"holds":       {http, "unknown", "adapter"},
		"status only": {"import \"net/http\"\n\ntype Mill struct{}\n\nfunc New() *Mill { return nil }\n\nfunc (Mill) Code() int { return http.StatusOK }\n", "", ""},
		"once":        {"import (\n\t\"net/http\"\n\t\"sync\"\n)\n\ntype Mill struct{ once sync.Once }\n\nfunc New() *Mill { return nil }\n\nfunc (m *Mill) Code() int {\n\tm.once.Do(setup)\n\treturn http.StatusOK\n}\n\nfunc setup() {}\n", "", ""},
		"telemetry":   {"import (\n\t\"net/http\"\n\n\t\"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc\"\n)\n\nfunc New() any { return otelgrpc.NewServerHandler() }\n\nfunc Code() int { return http.StatusOK }\n", "", ""},
		"command":     {"import (\n\t\"net/http\"\n\n\t\"gopkg.in/alecthomas/kingpin.v2\"\n)\n\nfunc New(c *kingpin.CmdClause) error {\n\t_, err := http.Get(\"x\")\n\treturn err\n}\n", "unknown", "adapter"},
		"answers":     {http + send + answer, "unknown", "adapter"},
		"sends more":  {http + send + answer + again, "adapter", ""},
		"few answers": {http + send + answer + strings.Repeat("\nfunc Pad() {\n}\n", 6), "adapter", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := goPackageNode(t, tc.src)
			if tc.role == "" && n.Role == "adapter" || tc.role != "" && n.Role != tc.role || n.CandidateRole != tc.candidate {
				t.Errorf("role = %q, candidate = %q, want %q and %q; evidence %v", n.Role, n.CandidateRole, tc.role, tc.candidate, n.Evidence)
			}
		})
	}
}

// goPackageNode classifies a module with one package, whose file has src after
// its package clause.
func goPackageNode(t *testing.T, src string) sourceindex.RoleNode {
	t.Helper()
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "go.mod"), "module example.com/mill\n\ngo 1.22\n")
	mustWriteTS(t, filepath.Join(root, "pkg", "pkg.go"), "package pkg\n\n"+src)
	idx, err := sourceindex.Build(root)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := discover.ImportGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range sourceindex.BuildRoleTopology(idx, graph).Packages {
		if n.Path == "pkg" {
			return n
		}
	}
	t.Fatal("package missing")
	return sourceindex.RoleNode{}
}
