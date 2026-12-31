package sourceindex

import (
	"reflect"
	"strings"
	"testing"
)

func TestTelemetrySigns(t *testing.T) {
	t.Parallel()
	const prom = "import \"github.com/prometheus/client_golang/prometheus\"\n\n"
	const otel = "import (\n\t\"context\"\n\n\t\"go.opentelemetry.io/otel\"\n)\n\n"
	for name, tc := range map[string]struct {
		srcs []string
		want TelemetrySigns
	}{
		"metric variables used from another file": {
			srcs: []string{
				prom + "var loads = prometheus.NewCounter(prometheus.CounterOpts{\n\tName: \"loads\",\n})\n\nvar limit = 3\n",
				"func Load() int {\n\tloads.Inc()\n\treturn limit\n}\n",
			},
			want: TelemetrySigns{Funcs: 1, Lines: 4, AllLines: 7},
		},
		"span from a tracer": {
			srcs: []string{otel + "var tracer = otel.Tracer(\"p\")\n\nfunc load(ctx context.Context) {\n\tctx, span := tracer.Start(ctx, \"load\")\n\tdefer span.End()\n\twork(ctx)\n}\n"},
			want: TelemetrySigns{Lines: 3, AllLines: 6},
		},
		"hands out a telemetry type": {
			srcs: []string{prom + "func Registry() *prometheus.Registry { return nil }\n\nfunc Name() string { return \"p\" }\n"},
			want: TelemetrySigns{Funcs: 2, Gives: 1, Lines: 1, AllLines: 2},
		},
		"only takes a telemetry type": {
			srcs: []string{prom + "func New(reg prometheus.Registerer) {\n\tkeep(1)\n}\n"},
			want: TelemetrySigns{Funcs: 1, Lines: 1, AllLines: 3},
		},
		"sets the provider": {
			srcs: []string{otel + "func Init(ctx context.Context) {\n\totel.SetTracerProvider(nil)\n}\n"},
			want: TelemetrySigns{Providers: 1, Funcs: 1, Lines: 1, AllLines: 3},
		},
		"statement that holds a function": {
			srcs: []string{prom + "var loads prometheus.Counter\n\nfunc run() {\n\teach(func() {\n\t\twork()\n\t\tloads.Inc()\n\t\twork()\n\t})\n}\n"},
			want: TelemetrySigns{Lines: 2, AllLines: 8},
		},
		"a callback's type is not held": {
			srcs: []string{prom + "func run(visit func(prometheus.Metric)) {\n\tkeep(2)\n\tuse(visit)\n}\n"},
			want: TelemetrySigns{Lines: 1, AllLines: 4},
		},
		"collector": {
			srcs: []string{"import \"go.opentelemetry.io/collector/pdata/ptrace\"\n\nfunc Clean(td ptrace.Traces) ptrace.Traces { return td }\n"},
			want: TelemetrySigns{Funcs: 1, AllLines: 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var srcs []string
			for _, s := range tc.srcs {
				srcs = append(srcs, "package p\n\n"+s)
			}
			if got := telemetrySignsOf(readGo(t, srcs...)); !reflect.DeepEqual(*got, tc.want) {
				t.Errorf("signs = %+v, want %+v", *got, tc.want)
			}
		})
	}
}

func TestJudgeTelemetry(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		signs *TelemetrySigns
		want  telemetryCall
	}{
		"not read":          {nil, telemetryYes},
		"no trace":          {&TelemetrySigns{}, telemetryNo},
		"provider":          {&TelemetrySigns{Providers: 1, Funcs: 9, AllLines: 100}, telemetryYes},
		"enough given":      {&TelemetrySigns{Funcs: 10, Gives: 2, AllLines: 100}, telemetryYes},
		"too few given":     {&TelemetrySigns{Funcs: 11, Gives: 2, AllLines: 100}, telemetryNo},
		"half of the lines": {&TelemetrySigns{Lines: 50, AllLines: 100}, telemetryYes},
		"under half":        {&TelemetrySigns{Lines: 49, AllLines: 100}, telemetryDoubt},
		"a fifth":           {&TelemetrySigns{Lines: 20, AllLines: 100}, telemetryDoubt},
		"under a fifth":     {&TelemetrySigns{Lines: 19, AllLines: 100}, telemetryNo},
	} {
		if got := tc.signs.judgeTelemetry(); got != tc.want {
			t.Errorf("%s: judged %v, want %v", name, got, tc.want)
		}
	}
}

func TestSettleTelemetry(t *testing.T) {
	t.Parallel()
	ev := PackageEvidence{Path: "internal/meter", Language: LangGo, ImportsPrometheus: true, TelemetrySigns: &TelemetrySigns{Lines: 30, AllLines: 100}}
	node := classifyPackage(ev, 0)
	if node.Role != RoleUnknown || node.CandidateRole != RoleObservability || strings.Join(node.Evidence, " ") != "imports_prometheus telemetry_lines:30/100" {
		t.Errorf("node = %+v, want an unknown that may be observability", node)
	}
	ev.TelemetrySigns.Lines = 60
	if node = classifyPackage(ev, 0); node.Role != RoleObservability || node.CandidateRole != "" {
		t.Errorf("node = %+v, want observability", node)
	}
	ev.TelemetrySigns.Lines = 5
	if node = classifyPackage(ev, 0); node.Role == RoleObservability || node.CandidateRole == RoleObservability {
		t.Errorf("node = %+v, want another role", node)
	}
	ev.TelemetryServesOnly = true
	if node = classifyPackage(ev, 0); node.Role == RoleObservability {
		t.Errorf("node = %+v, want no telemetry plumbing", node)
	}
}

// A telemetry package may read config beyond the import cap, in doubt too.
func TestMarkConfiguredTelemetry_doubt(t *testing.T) {
	t.Parallel()
	const meter, settings = "internal/meter", "internal/settings"
	pkgs := map[string]PackageEvidence{
		meter:    {Path: meter, Language: LangGo, ImportsPrometheus: true, TelemetrySigns: &TelemetrySigns{Lines: 30, AllLines: 100}},
		settings: {Path: settings, Language: LangGo, ConfigSurface: true, ExportedDecls: []string{"Settings", "ServerConfig"}},
	}
	imports := []string{settings}
	for _, p := range []string{"internal/a", "internal/b"} {
		pkgs[p] = PackageEvidence{Path: p, Language: LangGo}
		imports = append(imports, p)
	}
	for _, n := range BuildRoleTopology(Index{Packages: pkgs}, map[string][]string{meter: imports}).Packages {
		if n.Path == meter && n.CandidateRole != RoleObservability {
			t.Errorf("node = %+v, want an unknown that may be observability", n)
		}
	}
}
