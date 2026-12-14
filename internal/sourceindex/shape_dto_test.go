package sourceindex_test

import (
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestClassifyPackage_softShapeDTOAllowsHelpers(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{
		Path:          "internal/payloads",
		Name:          "payloads",
		JSONTags:      true,
		ExportedDecls: []string{"EventPayload", "ListPayload", "DatedItem"},
		ExportedFuncs: []string{"EventURL", "ListForInstance", "Validate"},
	}
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{
			"internal/payloads": ev,
			"internal/server": {
				Path: "internal/server", Name: "server", HasMain: true,
			},
		},
	}, map[string][]string{
		"internal/server":   {"internal/payloads"},
		"internal/payloads": {},
	})
	var payloads sourceindex.RoleNode
	for _, n := range topo.Packages {
		if n.Path == "internal/payloads" {
			payloads = n
			break
		}
	}
	if payloads.Role != sourceindex.RoleDTO {
		t.Fatalf("payloads role=%q want dto evidence=%v", payloads.Role, payloads.Evidence)
	}
	if !strings.Contains(strings.Join(payloads.Evidence, ","), "decl_heavy_export_surface") {
		t.Fatalf("expected decl_heavy evidence, got %v", payloads.Evidence)
	}
	if !topo.HasEdge("internal/server", "internal/payloads", sourceindex.EdgeFillsDTO) {
		t.Fatalf("expected fills_dto into soft dto; edges=%v", topo.Edges)
	}
}

func TestClassifyPackage_softShapeDTORejectsHTTP(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{
		Path:           "internal/lexapi",
		Name:           "lexapi",
		JSONTags:       true,
		ImportsNetHTTP: true,
		ExportedDecls:  []string{"Payload", "SheetRow"},
		ExportedFuncs:  []string{"MountWithResolver", "PayloadForInstance"},
	}
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{"internal/lexapi": ev},
	}, nil)
	if len(topo.Packages) != 1 || topo.Packages[0].Role == sourceindex.RoleDTO {
		t.Fatalf("http package must not be dto, got %+v", topo.Packages)
	}
}

func TestClassifyPackage_softShapeDTORejectsFuncHeavy(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{
		Path:          "internal/chronology",
		Name:          "chronology",
		JSONTags:      true,
		ExportedDecls: []string{"Row", "Spine"},
		ExportedFuncs: []string{"A", "B", "C", "D", "E", "F", "G"},
	}
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{"internal/chronology": ev},
	}, nil)
	if len(topo.Packages) != 1 || topo.Packages[0].Role == sourceindex.RoleDTO {
		t.Fatalf("func-heavy package must not be dto, got %+v", topo.Packages)
	}
}

func TestClassifyPackage_pureJSONStillDTO(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{
		Path:          "internal/board",
		Name:          "board",
		JSONTags:      true,
		ExportedDecls: []string{"Row"},
	}
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{"internal/board": ev},
	}, nil)
	if len(topo.Packages) != 1 || topo.Packages[0].Role != sourceindex.RoleDTO {
		t.Fatalf("pure json package want dto, got %+v", topo.Packages)
	}
}

// Each behaviour signal alone must rule a package out of the dto shape, even
// when its tagged types and few exports would otherwise match.
func TestClassifyPackage_shapeDTORejectsBehaviour(t *testing.T) {
	t.Parallel()
	signals := map[string]func(*sourceindex.PackageEvidence){
		"process_exec":   func(ev *sourceindex.PackageEvidence) { ev.ImportsOsExec = true },
		"file_write":     func(ev *sourceindex.PackageEvidence) { ev.ExportFileWrite = true },
		"cli_dispatch":   func(ev *sourceindex.PackageEvidence) { ev.CLIDispatchExport = true },
		"cli_flag_parse": func(ev *sourceindex.PackageEvidence) { ev.CLIFlagParse = true },
		"cli_subcommand": func(ev *sourceindex.PackageEvidence) { ev.CLISubcommand = true },
	}
	for name, setSignal := range signals {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ev := sourceindex.PackageEvidence{
				Path:          "internal/staging",
				Name:          "staging",
				JSONTags:      true,
				ExportedDecls: []string{"Options", "Report"},
				ExportedFuncs: []string{"Run"},
			}
			setSignal(&ev)
			topo := sourceindex.BuildRoleTopology(sourceindex.Index{
				Packages: map[string]sourceindex.PackageEvidence{ev.Path: ev},
			}, nil)
			if len(topo.Packages) != 1 || topo.Packages[0].Role == sourceindex.RoleDTO {
				t.Fatalf("package with %s must not be dto, got %+v", name, topo.Packages)
			}
		})
	}
}

// Naming alone is not behaviour: export-named helpers that do no I/O stay dto.
func TestClassifyPackage_shapeDTOKeepsExportNamedHelpers(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{
		Path:          "internal/payloads",
		Name:          "payloads",
		JSONTags:      true,
		ExportSurface: true,
		ExportedDecls: []string{"Payload", "Row"},
		ExportedFuncs: []string{"ExportName"},
	}
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{ev.Path: ev},
	}, nil)
	if len(topo.Packages) != 1 || topo.Packages[0].Role != sourceindex.RoleDTO {
		t.Fatalf("export-named pure helpers want dto, got %+v", topo.Packages)
	}
}

func dtoRole(t *testing.T, ev sourceindex.PackageEvidence) bool {
	t.Helper()
	topo := sourceindex.BuildRoleTopology(sourceindex.Index{
		Packages: map[string]sourceindex.PackageEvidence{ev.Path: ev},
	}, nil)
	if len(topo.Packages) != 1 {
		t.Fatalf("topology = %+v", topo.Packages)
	}
	return topo.Packages[0].Role == sourceindex.RoleDTO
}

// Module-level values such as logger and constants, and types with methods
// that do work, don't count toward the shape. Types whose methods only
// convert, validate or format their data still do. A Python package that
// binds a module-level logger is never a shape.
func TestClassifyPackage_shapeCountsOnlyDataTypes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		ev   sourceindex.PackageEvidence
		want bool
	}{
		"service with a logger": {sourceindex.PackageEvidence{
			Path: "shop/search", Language: sourceindex.LangPython, JSONTags: true,
			ExportedDecls:   []string{"SearchResult", "SearchService", "logger"},
			ValueDecls:      []string{"logger"},
			ExportedMethods: []string{"SearchService.close", "SearchService.search"},
		}, false},
		"models with conversions": {sourceindex.PackageEvidence{
			Path: "shop/chunks", Language: sourceindex.LangPython, JSONTags: true,
			ExportedDecls:   []string{"Chunk", "Page", "SourceType"},
			ExportedMethods: []string{"Chunk.from_node", "Page.to_dict", "Page.model_copy"},
		}, true},
		"runner beside data classes, with a logger": {sourceindex.PackageEvidence{
			Path: "shop/migrations", Language: sourceindex.LangPython, JSONTags: true,
			ExportedDecls:   []string{"AppliedMigration", "Migration", "MigrationRunner", "logger"},
			ValueDecls:      []string{"logger"},
			DeclCalls:       map[string]string{"logger": "logging.getLogger"},
			ExportedMethods: []string{"MigrationRunner.run_down", "MigrationRunner.run_up"},
		}, false},
		"go types with formatting": {sourceindex.PackageEvidence{
			Path: "internal/money", JSONTags: true,
			ExportedDecls:   []string{"Amount", "Currency"},
			ExportedMethods: []string{"Amount.String", "Currency.MarshalJSON"},
		}, true},
		"go constants beside a client": {sourceindex.PackageEvidence{
			Path: "internal/vault", JSONTags: true,
			ExportedDecls:   []string{"Client", "DefaultPort", "Secret", "TimeoutSeconds"},
			ValueDecls:      []string{"DefaultPort", "TimeoutSeconds"},
			ExportedMethods: []string{"Client.Fetch", "Client.Token"},
		}, false},
	} {
		if got := dtoRole(t, tc.ev); got != tc.want {
			t.Errorf("%s: dto = %v, want %v", name, got, tc.want)
		}
	}
}
