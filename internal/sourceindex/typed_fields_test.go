package sourceindex

import (
	"context"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/gorepo"
)

// A nil context is refused before any load starts.
func TestApplyTypedFields_nilContext(t *testing.T) {
	t.Parallel()
	//nolint:staticcheck // the test passes a nil context on purpose.
	if _, _, err := ApplyTypedFields(nil, Index{}, t.TempDir(), nil); err == nil {
		t.Fatal("ApplyTypedFields(nil ctx) returned no error")
	}
}

// A module the type checker can't load leaves every Go package with its
// syntax fields, counted as a failed load, and does not fail the harvest.
func TestApplyTypedFields_loadFailureKeepsSyntax(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	syntax := map[string]ImportUse{"yard": {Types: []string{"Runtime"}, Fields: map[string][]string{"Runtime": {"Bell"}}}}
	idx := Index{Packages: map[string]PackageEvidence{
		"trainer": {Path: "trainer", Language: LangGo, ImportUses: syntax},
		"web":     {Path: "web", Language: LangTypeScript},
	}}
	got, report, err := ApplyTypedFields(context.Background(), idx, root, []gorepo.Module{{Dir: root + "/missing"}})
	if err != nil {
		t.Fatalf("ApplyTypedFields: %v", err)
	}
	if report.LoadError == "" {
		t.Fatal("report has no load error")
	}
	if report.Typed != 0 || !reflect.DeepEqual(report.Fallback, map[string]int{FallbackLoadFailed: 1}) {
		t.Fatalf("report = %+v, want one failed load", report)
	}
	if uses := got.Packages["trainer"].ImportUses; !reflect.DeepEqual(uses, syntax) {
		t.Fatalf("ImportUses = %v, want the syntax result %v", uses, syntax)
	}
}

// Typed fields replace the syntax ones on every import, and an import with
// no reads is still marked as checked.
func TestWithTypedFields(t *testing.T) {
	t.Parallel()
	uses := map[string]ImportUse{
		"yard": {Types: []string{"Runtime"}, Fields: map[string][]string{"Runtime": {"Bell", "Open"}}},
		"bell": {Types: []string{"Bell"}},
	}
	typed := map[string]map[string]map[string]struct{}{
		"yard": {"Runtime": {"Bell": {}, "Feed": {}}},
	}
	want := map[string]ImportUse{
		"yard": {Types: []string{"Runtime"}, Fields: map[string][]string{"Runtime": {"Bell", "Feed"}}, Typed: true},
		"bell": {Types: []string{"Bell"}, Typed: true},
	}
	if got := withTypedFields(uses, typed); !reflect.DeepEqual(got, want) {
		t.Fatalf("withTypedFields:\n got  %v\n want %v", got, want)
	}
}
