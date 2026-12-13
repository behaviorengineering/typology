package assemblygraph_test

import (
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

func TestFromHarvest_unread(t *testing.T) {
	t.Parallel()
	h := evidence.Result{Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
		"typescript:src/orchard": {
			Path: "src/orchard", Language: sourceindex.LangTypeScript,
			ParseFailures: 1, SkippedFolderImports: 2, UnresolvedAliasImports: 3,
		},
		"typescript:src/kitchen": {
			Path: "src/kitchen", Language: sourceindex.LangTypeScript,
			SkippedFolderImports: 1, UnresolvedRelativeImports: 4,
		},
	}}}
	got := assemblygraph.FromHarvest(h).Unread
	want := &assemblygraph.Unread{
		ParseFailures:             1,
		SkippedFolderImports:      3,
		UnresolvedAliasImports:    3,
		UnresolvedRelativeImports: 4,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Unread = %+v, want %+v", got, want)
	}
	if got := assemblygraph.FromHarvest(evidence.Result{}).Unread; got != nil {
		t.Fatalf("Unread on a clean harvest = %+v, want nil", got)
	}
}
