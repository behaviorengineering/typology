package sourceindex_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/discover"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// A Go package is a server when its own code receives requests, not when it
// carries HTTP names, embedded files or generated stubs.
func TestShape_goServerSigns(t *testing.T) {
	t.Parallel()
	const handler = "(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }"
	const filler = "\nfunc Sum(xs []int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tn += x\n\t}\n\treturn n\n}\n"
	long := "func Long(n int) int {\n" + strings.Repeat("\tn++\n", 30) + "\treturn n\n}\n"
	const http = "import \"net/http\"\n\n"
	for name, tc := range map[string]struct {
		src       string
		role      string // empty means anything but server
		candidate string
	}{
		"route":     {http + "func Handler() http.Handler {\n\tm := http.NewServeMux()\n\tm.HandleFunc(\"/a\", func" + handler + ")\n\treturn m\n}\n" + filler, "server", ""},
		"listens":   {http + "func Handler() error {\n\treturn http.ListenAndServe(\":80\", nil)\n}\n" + filler, "server", ""},
		"service":   {"import \"google.golang.org/grpc\"\n\ntype Server struct{}\n\nfunc Serve(s *grpc.Server, srv *Server) { pb.RegisterMillServer(s, srv) }\n" + long, "server", ""},
		"callback":  {http + "func Handler() http.Handler {\n\tm := http.NewServeMux()\n\tm.HandleFunc(\"/a\", nil)\n\treturn m\n}\n" + long, "unknown", "server"},
		"metrics":   {http + "func Handler(m *http.ServeMux) {\n\tm.Handle(\"/metrics\", nil)\n}\n", "", ""},
		"start-up":  {http + "func Handler(m *http.ServeMux) error {\n\tm.Handle(\"/metrics\", nil)\n\treturn http.ListenAndServe(\":80\", m)\n}\n", "unknown", "server"},
		"handlers":  {http + "type API struct{}\n\nfunc (API) ServeHTTP" + handler + "\n", "server", ""},
		"trace":     {http + "type API struct{}\n\nfunc (API) ServeHTTP" + handler + "\n" + filler, "unknown", "server"},
		"name only": {http + "type Handler interface{ Client() *http.Client }\n" + filler, "", ""},
		"offers":    {"import \"google.golang.org/grpc\"\n\ntype Server struct{}\n\nfunc RegisterMillServer(s *grpc.Server, srv *Server) { _, _ = s, srv }\n" + filler, "", ""},
		"wrapper":   {http + "func Handler(next http.Handler) http.Handler {\n\treturn http.HandlerFunc(func" + handler + ")\n}\n" + filler, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mustWriteTS(t, filepath.Join(root, "go.mod"), "module example.com/mill\n\ngo 1.22\n")
			src := tc.src
			mustWriteTS(t, filepath.Join(root, "pkg", "pkg.go"), "package pkg\n\n"+src)
			idx, err := sourceindex.Build(root)
			if err != nil {
				t.Fatal(err)
			}
			graph, err := discover.ImportGraph(root)
			if err != nil {
				t.Fatal(err)
			}
			topo := sourceindex.BuildRoleTopology(idx, graph)
			for _, n := range topo.Packages {
				if n.Path != "pkg" {
					continue
				}
				if tc.role == "" && n.Role == "server" || tc.role != "" && n.Role != tc.role || n.CandidateRole != tc.candidate {
					t.Errorf("role = %q, candidate = %q, want %q and %q; evidence %v", n.Role, n.CandidateRole, tc.role, tc.candidate, n.Evidence)
				}
				return
			}
			t.Error("package missing")
		})
	}
}
