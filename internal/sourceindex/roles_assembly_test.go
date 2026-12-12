package sourceindex_test

import (
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func roleOf(t *testing.T, topo sourceindex.RoleTopology, path string) sourceindex.RoleNode {
	t.Helper()
	for _, n := range topo.Packages {
		if n.Path == path {
			return n
		}
	}
	t.Fatalf("no role node for %s in %+v", path, topo.Packages)
	return sourceindex.RoleNode{}
}

// A package that returns an http.Handler and imports a server package
// assembles routes, so it is a server. Middleware that imports no server
// keeps its first label.
func TestBuildRoleTopology_handlerAssemblerIsServer(t *testing.T) {
	t.Parallel()
	idx := sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
		"internal/api": {
			Path: "internal/api", Name: "api", ImportsNetHTTP: true, HTTPHandlerResult: true,
			ExportedFuncs: []string{"Handler"}, ExportedDecls: []string{"Config"},
		},
		"internal/api/orders": {
			Path: "internal/api/orders", Name: "orders", ImportsNetHTTP: true, HTTPRouteRegister: true,
			ExportedFuncs: []string{"Register"},
		},
		"internal/mw": {
			Path: "internal/mw", Name: "mw", ImportsNetHTTP: true, HTTPHandlerResult: true,
			ExportedFuncs: []string{"WrapHandler"},
		},
	}}
	graph := map[string][]string{
		"internal/api":        {"internal/api/orders"},
		"internal/api/orders": {},
		"internal/mw":         {},
	}
	topo := sourceindex.BuildRoleTopology(idx, graph)

	api := roleOf(t, topo, "internal/api")
	if api.Role != sourceindex.RoleHTTPSurface {
		t.Fatalf("assembler role=%q want server evidence=%v", api.Role, api.Evidence)
	}
	if !strings.Contains(strings.Join(api.Evidence, ","), "assembles_servers") {
		t.Fatalf("assembler evidence=%v want assembles_servers", api.Evidence)
	}
	if mw := roleOf(t, topo, "internal/mw"); mw.Role == sourceindex.RoleHTTPSurface {
		t.Fatalf("middleware importing no server must not be a server, evidence=%v", mw.Evidence)
	}
}

// Importing OpenTelemetry or Prometheus alone does not make a package
// observability: a telemetry package imports little of its own codebase,
// while an instrumented domain package or test harness imports a lot.
func TestBuildRoleTopology_observabilityIsALeafTelemetryPackage(t *testing.T) {
	t.Parallel()
	deps := []string{"internal/a", "internal/b", "internal/c"}
	cases := map[string]struct {
		ev      sourceindex.PackageEvidence
		imports []string
		want    bool
	}{
		"telemetry boot package": {
			ev:   sourceindex.PackageEvidence{ImportsOTel: true, ExportedFuncs: []string{"Init"}},
			want: true,
		},
		"metrics package that reads one config package": {
			ev:      sourceindex.PackageEvidence{ImportsPrometheus: true, ExportedFuncs: []string{"NewRegistry"}},
			imports: deps[:1],
			want:    true,
		},
		"telemetry package that reads two packages and its config": {
			ev:      sourceindex.PackageEvidence{ImportsOTel: true, ExportedFuncs: []string{"ConfigureTracing"}},
			imports: []string{"internal/a", "internal/b", "internal/settings"},
			want:    true,
		},
		"instrumented domain package that also reads config": {
			ev:      sourceindex.PackageEvidence{ImportsPrometheus: true, ExportedFuncs: []string{"NewDispatcherMetrics", "Dispatch"}},
			imports: append(append([]string(nil), deps...), "internal/settings"),
			want:    false,
		},
		"instrumented domain package": {
			ev:      sourceindex.PackageEvidence{ImportsPrometheus: true, ExportedFuncs: []string{"NewDispatcherMetrics", "Dispatch"}},
			imports: deps,
			want:    false,
		},
		"test harness that imports otel": {
			ev:      sourceindex.PackageEvidence{ImportsOTel: true, ExportedFuncs: []string{"WithSpanExporter", "NewTestCluster"}},
			imports: deps,
			want:    false,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ev := tc.ev
			ev.Path, ev.Name = "internal/pkg", "pkg"
			pkgs := map[string]sourceindex.PackageEvidence{ev.Path: ev}
			graph := map[string][]string{ev.Path: tc.imports}
			for _, d := range tc.imports {
				pkgs[d] = sourceindex.PackageEvidence{Path: d, Name: d[len("internal/"):]}
				graph[d] = nil
			}
			pkgs["internal/settings"] = sourceindex.PackageEvidence{
				Path: "internal/settings", Name: "settings", ConfigSurface: true, ExportedDecls: []string{"Settings", "ServerConfig"},
			}
			topo := sourceindex.BuildRoleTopology(sourceindex.Index{Packages: pkgs}, graph)
			got := roleOf(t, topo, ev.Path).Role == sourceindex.RoleObservability
			if got != tc.want {
				t.Fatalf("observability=%v want %v with %d internal imports", got, tc.want, len(tc.imports))
			}
		})
	}
}
