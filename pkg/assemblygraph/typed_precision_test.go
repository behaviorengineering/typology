package assemblygraph_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

// The kennel fixture has a container, yard, and four packages that take its
// Runtime as a parameter. The type checker finds the field trainer reads
// through an embedded runtime, and drops the field groomer reads on another
// struct field of the same name. The porch package, with a file only plan9
// builds, and the shed package, which does not type-check, keep the syntax
// result. Root edges stay syntax in both runs.
func TestBuild_typedPrecision(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "typed", "kennel"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		precision string
		want      map[string]string
		typed     int
		fallback  map[string]int
	}{
		{
			name:      "typed",
			precision: assemblygraph.PrecisionTyped,
			want: map[string]string{
				"cmd/kennel -> yard": "root syntax",
				"groomer -> yard":    "parameter Bell typed",
				"porch -> yard":      "parameter Bell,Leash syntax",
				"shed -> yard":       "parameter Feed syntax",
				"trainer -> yard":    "parameter Bell,Feed,Whistle typed",
			},
			typed:    7,
			fallback: map[string]int{"files another platform builds": 1, "type errors": 1},
		},
		{
			name:      "syntax",
			precision: assemblygraph.PrecisionSyntax,
			want: map[string]string{
				"cmd/kennel -> yard": "root syntax",
				"groomer -> yard":    "parameter Bell,Open syntax",
				"porch -> yard":      "parameter Bell,Leash syntax",
				"shed -> yard":       "parameter Feed syntax",
				"trainer -> yard":    "parameter Bell,Whistle syntax",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, err := assemblygraph.Build(assemblygraph.BuildOptions{RepoRoot: dir, Precision: tc.precision})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if got := casePrecisions(g); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("cases:\n got  %v\n want %v", got, tc.want)
			}
			if tc.precision == assemblygraph.PrecisionSyntax {
				if g.TypedLoad != nil {
					t.Fatalf("TypedLoad = %+v, want nil for a syntax run", g.TypedLoad)
				}
				return
			}
			if g.TypedLoad == nil {
				t.Fatal("TypedLoad is nil for a typed run")
			}
			if g.TypedLoad.Typed != tc.typed || !reflect.DeepEqual(g.TypedLoad.Fallback, tc.fallback) {
				t.Fatalf("TypedLoad = %+v, want %d typed and fallback %v", g.TypedLoad, tc.typed, tc.fallback)
			}
		})
	}
}

// casePrecisions renders every cable with a container case as
// "case [fields] precision".
func casePrecisions(g assemblygraph.Graph) map[string]string {
	pathByID := map[string]string{}
	for _, n := range g.Nodes {
		pathByID[n.ID] = n.Path
	}
	out := map[string]string{}
	for _, e := range g.Edges {
		if e.ContainerCase == "" {
			continue
		}
		parts := []string{e.ContainerCase}
		if len(e.AdvisoryFields) > 0 {
			parts = append(parts, strings.Join(e.AdvisoryFields, ","))
		}
		parts = append(parts, e.Precision)
		out[pathByID[e.Source]+" -> "+pathByID[e.Target]] = strings.Join(parts, " ")
	}
	return out
}
