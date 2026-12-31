package sourceindex_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestTelemetryPlumbing_go(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		files        map[string]string
		wantPlumbing string
	}{
		{
			name: "own_server_for_promhttp",
			files: map[string]string{
				"metrics/server.go": `package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func Serve(addr string, reg *prometheus.Registry) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP)
	return http.ListenAndServe(addr, mux)
}
`,
			},
			wantPlumbing: "telemetry_handlers_only",
		},
		{
			name: "pprof_handlers_from_a_package_map",
			files: map[string]string{
				"metrics/handlers.go": `package metrics

import (
	"net/http"
	"net/http/pprof"
)

var debugHandlers = map[string]http.HandlerFunc{
	"/debug/pprof":         pprof.Index,
	"/debug/pprof/profile": pprof.Profile,
}
`,
				"metrics/server.go": `package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var Registry = prometheus.NewRegistry()

func Serve(addr string) error {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	for path, handler := range debugHandlers {
		mux.Handle(path, http.HandlerFunc(handler))
	}
	return http.ListenAndServe(addr, mux)
}
`,
			},
			wantPlumbing: "telemetry_handlers_only",
		},
		{
			name: "otel_wrapper_with_a_pass_through_handler",
			files: map[string]string{
				"telemetry/http.go": `package telemetry

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/trace"
)

func Wrap(h http.Handler, name string) http.Handler {
	return otelhttp.NewHandler(&debugHandler{handler: h}, name)
}

func Transport(rt http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(rt)
}

type debugHandler struct{ handler http.Handler }

func (d *debugHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = trace.SpanFromContext(r.Context())
	d.handler.ServeHTTP(w, r)
}
`,
			},
			wantPlumbing: "telemetry_wrapper_only",
		},
		{
			name: "app_route_beside_metrics_stays_server",
			files: map[string]string{
				"api/server.go": `package api

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func handleOrders(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func Serve(addr string) error {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/orders", handleOrders)
	return http.ListenAndServe(addr, mux)
}
`,
			},
		},
		{
			name: "wrapper_that_answers_itself_stays_server",
			files: map[string]string{
				"auth/middleware.go": `package auth

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func Wrap(h http.Handler) http.Handler {
	return otelhttp.NewHandler(&guard{next: h}, "auth")
}

type guard struct{ next http.Handler }

func (g *guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		http.Error(w, "unauthorised", http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}
`,
			},
		},
		{
			name: "wrapper_that_starts_a_server_stays_server",
			files: map[string]string{
				"web/server.go": `package web

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func Serve(addr string, h http.Handler) error {
	return http.ListenAndServe(addr, otelhttp.NewHandler(h, "web"))
}
`,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			mustWrite(t, filepath.Join(repo, "go.mod"), "module example.com/telemetry\n\ngo 1.26.5\n")
			pkg := ""
			for rel, body := range tc.files {
				mustWrite(t, filepath.Join(repo, rel), body)
				pkg = filepath.ToSlash(filepath.Dir(rel))
			}
			h, err := evidence.Harvest(evidence.HarvestOptions{RepoRoot: repo})
			if err != nil {
				t.Fatal(err)
			}
			node := findRoleNode(t, h.Topo, pkg)
			plumbing := slices.Contains(node.Evidence, "telemetry_plumbing")
			// The share of telemetry lines settles the label, and is tested apart.
			suspected := node.Role == sourceindex.RoleObservability || node.CandidateRole == sourceindex.RoleObservability
			if tc.wantPlumbing == "" {
				if plumbing || suspected {
					t.Fatalf("%s: role %q evidence %v, want no telemetry plumbing", pkg, node.Role, node.Evidence)
				}
				return
			}
			if !suspected || !plumbing || !slices.Contains(node.Evidence, tc.wantPlumbing) {
				t.Fatalf("%s: role %q evidence %v, want observability with %s", pkg, node.Role, node.Evidence, tc.wantPlumbing)
			}
		})
	}
}
