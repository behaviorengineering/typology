package cli

import (
	"testing"

	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

func TestPrecisionLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		load *assemblygraph.TypedLoad
		want string
	}{
		{name: "skipped", want: "assembly-graph: precision syntax (typed load skipped)"},
		{
			name: "all typed",
			load: &assemblygraph.TypedLoad{Typed: 12},
			want: "assembly-graph: precision typed for 12 packages",
		},
		{
			name: "fallbacks",
			load: &assemblygraph.TypedLoad{Typed: 7, Fallback: map[string]int{"type errors": 1, "load failed": 3}, LoadError: "no go.mod"},
			want: "assembly-graph: precision typed for 7 packages; 4 kept syntax (load failed: 3, type errors: 1); load error: no go.mod",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := precisionLine("assembly-graph", tc.load); got != tc.want {
				t.Fatalf("precisionLine:\n got  %q\n want %q", got, tc.want)
			}
		})
	}
}
