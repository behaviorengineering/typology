package sourceindex

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// goEvidenceSnippets are packages, one string for each file, written to reach
// every rule and the syntax that parsers shape differently.
var goEvidenceSnippets = map[string][]string{
	"container kept in a variable": {
		"package p\n\nimport \"go.uber.org/dig\"\n\nvar c *dig.Container\n\nfunc Init() { fresh := dig.New(); c = fresh }\n",
		"package p\n\nfunc Get[T any]() (T, error) { var out T; err := c.Invoke(func(v T) { out = v }); return out, err }\n\nfunc Raw() (error, any) { return nil, &c.x.y }\n\nfunc Shadowed(c int) int { return c }\n",
	},
	"container kept in a field": {
		"package p\n\nimport \"github.com/samber/do/v2\"\n\ntype App struct{ i any }\n\nfunc New() *App { i := do.New(); return &App{i: i} }\n",
	},
	"container dropped": {
		"package p\n\nimport \"go.uber.org/fx\"\n\nfunc Run() { app := fx.New(); app.Run(); _ = fx.New(); for _, x := range fx.New() { _ = x } }\n",
	},
	"service bag": {
		"package p\n\nimport (\n\t\"example.com/a\"\n\tbee \"example.com/b\"\n\t\"example.com/c/v2\"\n)\n\ntype Runtime struct {\n\ta.A\n\tB, B2 *bee.B\n\tM map[string][]c.C\n\tG a.Box[bee.X]\n}\n\nfunc (r *Runtime) Use() { r.B.Start(); r.a.Stop(); var q bee.B; q.Go(); b := r.B; b.No() }\n\nfunc Take(x any, p a.A, rest ...bee.B) { _ = x.(*c.C); p.Name(); _ = a.Default().Then; bee := p; bee.Hidden(); switch y := x.(type) { case a.Z: y.Q() } }\n\ntype I interface {\n\ta.Face\n\tDo(bee.Arg) a.Res\n}\n",
	},
	"dot and blank imports": {
		"package p\n\nimport (\n\t. \"example.com/a\"\n\t_ \"example.com/b\"\n)\n\nvar X = Thing\n",
	},
	"telemetry only": {
		"package p\n\nimport (\n\t\"net/http\"\n\t\"net/http/pprof\"\n\n\t\"github.com/prometheus/client_golang/prometheus/promhttp\"\n)\n\nvar routes = map[string]http.Handler{\"/m\": promhttp.Handler()}\n\nfunc Mount(mux *http.ServeMux) {\n\th := promhttp.Handler()\n\tmux.Handle(\"/a\", h)\n\tmux.HandleFunc(\"/b\", pprof.Index)\n\tmux.HandleFunc(\"/c\", promhttp.Handler().ServeHTTP)\n\tmux.Handle(\"/d\", http.HandlerFunc(pprof.Index))\n\tfor path, r := range routes {\n\t\tmux.Handle(path, r)\n\t}\n}\n",
	},
	"telemetry and another handler": {
		"package p\n\nimport (\n\t\"net/http\"\n\t\"net/http/pprof\"\n)\n\nfunc Mount(mux *http.ServeMux, own http.Handler) { mux.HandleFunc(\"/b\", pprof.Index); mux.Handle(\"/o\", own) }\n",
	},
	"telemetry wrapper": {
		"package p\n\nimport (\n\t\"net/http\"\n\n\t\"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp\"\n)\n\ntype T struct{ next http.Handler }\n\nfunc (t *T) ServeHTTP(w http.ResponseWriter, r *http.Request) { t.next.ServeHTTP(w, r) }\n\nfunc Wrap(h http.Handler) http.Handler { return otelhttp.NewHandler(h, \"x\") }\n",
	},
	"server": {
		"package p\n\nimport (\n\t\"net/http\"\n\n\t\"github.com/go-chi/chi/v5\"\n\t\"google.golang.org/grpc\"\n)\n\nfunc NewMux(mux *http.ServeMux) http.Handler {\n\tr := chi.NewRouter()\n\tr.GET(\"/x\", nil)\n\thttp.FileServer(nil)\n\thttp.ListenAndServe(\"\", mux)\n\treturn nil\n}\n\nfunc Hello(w http.ResponseWriter, r *http.Request) { http.Error(w, \"\", 1) }\n\nfunc RegisterMillServer(s *grpc.Server) {}\n",
	},
	"embeds": {
		"package p\n\nimport \"embed\"\n\n// Assets.\n//\n//go:embed static/*.html\nvar A embed.FS\n\nvar (\n\t// x\n\tB int // go:embed not\n\n\t//go:embed data.txt\n\tC string\n)\n",
	},
	"adapter": {
		"package p\n\nimport (\n\t\"context\"\n\t\"database/sql\"\n\t\"net/http\"\n\n\t\"example.com/cloud-sdk/s3\"\n\t\"github.com/redis/go-redis/v9\"\n\t\"github.com/spf13/cobra\"\n)\n\ntype PageClient struct {\n\tc http.Client\n\tcmd *cobra.Command\n}\n\nfunc NewPage() *PageClient { sql.Open(\"\", \"\"); redis.NewClient(nil); s3.NewUploadClient(); return nil }\n\nfunc (p *PageClient) RoundTrip(ctx context.Context, once x) {\n\tp.c.Do(nil)\n\tonce.Do(nil)\n\tp.mu.Do(func() {})\n\tu.Query()\n\tdb.Query(\"q\")\n\tdb.BeginTx(ctx, nil)\n\t(p.db).Exec(\"q\")\n}\n",
	},
	"settings": {
		"package p\n\nimport (\n\t\"flag\"\n\t\"os\"\n\n\t\"gopkg.in/yaml.v3\"\n)\n\ntype Inner struct{ A string }\n\ntype Options struct {\n\tIn map[string]*Inner `yaml:\"in\"`\n}\n\nfunc (o *Options) Bind(f *flag.FlagSet) {}\n\nfunc (i Inner) Check() {}\n\nfunc Load(p string) (o Options) {\n\tb, _ := os.ReadFile(p)\n\tyaml.Unmarshal(b, &o)\n\to.In = map[string]*Inner{\"a\": {A: os.Getenv(\"A\")}}\n\treturn o\n}\n\nfunc other(n ...Options) int {\n\treturn 1\n}\n",
	},
	"commands": {
		"package p\n\nimport (\n\tcli \"github.com/urfave/cli/v2\"\n\t\"github.com/spf13/cobra\"\n\t\"gopkg.in/alecthomas/kingpin.v2\"\n)\n\nvar (\n\troot = &cobra.Command{\n\t\tUse: \"x\",\n\t}\n\tkin = kingpin.New(\"a\", \"b\")\n\tnum = 1\n)\n\nvar plain = 1\n\ntype mill struct{}\n\nfunc (mill) Run(args []string) int { return 0 }\nfunc (mill) Stop(args []string) int { return 0 }\nfunc Run(args []string) int { return 0 }\n\nfunc act(c *cli.Context, n int) error {\n\treturn nil\n}\n\nfunc rest(c ...*cobra.Command) {}\n\nfunc New() *cli.App {\n\treturn &cli.App{Commands: []*cli.Command{{Name: \"y\"}, &cli.Command{}}}\n}\n",
	},
	"work": {
		"package p\n\nimport (\n\t\"context\"\n\t\"io\"\n\t\"os\"\n\t\"os/exec\"\n)\n\nvar run = func(ctx context.Context) { exec.Command(\"x\") }\n\nfunc Run(ctx context.Context, args []string, out io.Writer, ch chan int) (err error) {\n\tgo func() { ch <- 1 }()\n\tselect {\n\tcase v, ok := <-ch:\n\t\t_, _ = v, ok\n\tdefault:\n\t}\n\tos.WriteFile(\"\", nil, 0)\n\treturn\n}\n",
	},
	"roles": {
		"package p\n\nimport (\n\t\"context\"\n\t\"flag\"\n\n\t\"github.com/hibiken/asynq\"\n\t\"github.com/spf13/cobra\"\n\t\"testing\"\n)\n\ntype JobRunner struct{}\n\nfunc (JobRunner) Kind() string { return \"\" }\nfunc (JobRunner) Validate() {}\nfunc (JobRunner) Run() {}\n\nfunc Register(r *ModuleRegistry) map[string]core.Module { Register(nil); s.UpsertChunks(); return nil }\nfunc Enqueue() {}\nfunc Sync(ctx context.Context) {}\nfunc Watch() {}\nfunc Build() (*Page, error) { return nil, nil }\nfunc MarshalX() {}\nfunc Execute() { flag.Parse() }\n\nfunc cases(s string, v any) {\n\tswitch s {\n\tcase \"a\", \"b\":\n\tcase \"c\":\n\t}\n\tswitch v.(type) {\n\tcase nil, int, string, bool:\n\t}\n}\n",
	},
	"subcommands on a type only": {
		"package p\n\nfunc f(v any, b bool) {\n\tswitch x := 1; v := v.(type) {\n\tcase nil, int, string, bool:\n\t\t_, _ = v, x\n\t}\n\tswitch b {\n\tcase true, false:\n\t}\n\tswitch {\n\tcase f == nil:\n\t}\n}\n",
	},
	"declarations": {
		"// Package p does this. And that.\n//\n//nolint:all\npackage p\n\ntype ErrA struct{}\ntype fault error\n\ntype (\n\t// Doer does.\n\tDoer interface{ Do() }\n\tAlias = Doer\n\tdata struct {\n\t\tA int `json:\"a\"`\n\t}\n)\n\nfunc NewDoer() Doer { helper(); return nil }\n\nfunc helper() {}\n\nconst (\n\tMax, min = 1, 2\n\tErrB = 3\n)\n\nfunc (b *Box[T]) Skipped() {}\nfunc (d data) Kept() {}\nfunc (d *data) lower() {}\n",
	},
	"main": {"package main\n\nfunc main() {}\n"},
	"generated contract": {
		"// Code generated by protoc-gen-go. DO NOT EDIT.\n// versions:\n\n// source: a.proto\n\npackage p\n\ntype A struct{}\n",
	},
	"local names over package names": {
		"package p\n\nimport \"example.com/a\"\n\nvar std = a.New()\n\nfunc Default() *a.T { return std }\nfunc Loaded() *a.T { return std.Load() }\nfunc Local() *a.T { std := a.New(); return std }\nfunc InLoop() *a.T { for _, std := range all { return std }; return nil }\nfunc InIf() *a.T { if std := a.New(); std != nil { return std } else { return std } }\nfunc AfterBlock() *a.T { { std := 1; _ = std }; return std }\nfunc InLambda() *a.T { f := func() any { return std }; f(); return nil }\nfunc ByCase(v any) any { switch std := v.(type) { case int: return std }; return nil }\n",
	},
}

var updateSnippets = flag.Bool("update", false, "write the snippets' evidence instead of comparing it")

const snippetEvidenceFile = "testdata/go_snippet_evidence.json"

// The expected evidence was written by the go/ast reader that this one
// replaced. Run with -update after a reviewed change to a rule or a snippet.
func TestGoEvidence_snippets(t *testing.T) {
	t.Parallel()
	local := withFrameworkNames(map[string]string{"example.com/a": "a", "example.com/b": "b", "example.com/c/v2": "c"})
	have, filled := map[string]map[string]string{}, map[string]bool{}
	for name, srcs := range goEvidenceSnippets {
		have[name] = map[string]string{}
		v := reflect.ValueOf(snippetEvidence(t, srcs, local))
		for i := range v.NumField() {
			field := v.Type().Field(i).Name
			if v.Field(i).IsZero() || field == "importUses" {
				continue
			}
			filled[field] = true
			value := fmt.Sprintf("%v", v.Field(i))
			if v.Field(i).CanInterface() {
				value = asJSON(v.Field(i).Interface())
			}
			have[name][field] = value
		}
	}
	if *updateSnippets {
		out, err := json.MarshalIndent(have, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(snippetEvidenceFile, append(out, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(snippetEvidenceFile)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for name := range goEvidenceSnippets {
		for field := range filled {
			if want[name][field] != have[name][field] {
				t.Errorf("%s: %s\n want %s\n have %s", name, field, want[name][field], have[name][field])
			}
		}
	}
	// Other languages' readers, or the index build, fill these.
	others := []string{
		"Path", "Files", "DeclCalls", "DefaultExportsBehaviour", "SkippedFolderImports", "UnresolvedAliasImports",
		"UnresolvedRelativeImports", "ParseFailures", "JobTaskDecorator", "ValidationSurface", "ConfigSurface",
		"LocatorSurface", "ServiceBagTypes", "ExportedVars", "FrameworkUses", "ContainerClasses", "NestModuleWiring", "importUses",
	}
	typ := reflect.TypeFor[PackageEvidence]()
	for i := range typ.NumField() {
		if field := typ.Field(i).Name; !filled[field] && !slices.Contains(others, field) {
			t.Errorf("no snippet fills %s, so nothing checks it", field)
		}
	}
}

func snippetEvidence(t *testing.T, srcs []string, local map[string]string) PackageEvidence {
	t.Helper()
	reader := newTreeGoReader(meaning.NewGoReader())
	ev := PackageEvidence{Name: "p", Language: LangGo}
	if srcs[0] == goEvidenceSnippets["main"][0] {
		ev.Name = "main"
	}
	scan := newGoScan(&ev)
	for _, src := range srcs {
		if err := reader.read("p.go", []byte(src), scan); err != nil {
			t.Fatal(err)
		}
	}
	scan.finish()
	reader.finish(&ev)
	ev.ImportUses = ev.importUses.result(local)
	return ev
}

func asJSON(v any) string {
	out, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(out)
}
