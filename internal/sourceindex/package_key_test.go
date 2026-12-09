package sourceindex_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestPackageKey_includesLanguage(t *testing.T) {
	t.Parallel()
	ev := sourceindex.PackageEvidence{Path: "src/appboard", Language: sourceindex.LangTypeScript}
	got := sourceindex.PackageKey(ev)
	if got != "typescript:src/appboard" {
		t.Fatalf("PackageKey=%q", got)
	}
	goEv := sourceindex.PackageEvidence{Path: "internal/svc"}
	if sourceindex.PackageKey(goEv) != "go:internal/svc" {
		t.Fatalf("empty language should default to go, got %q", sourceindex.PackageKey(goEv))
	}
}

func TestWithLanguageKeys_keepsBothLanguagesOnSamePath(t *testing.T) {
	t.Parallel()
	idx := sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
		"src/appboard": {Path: "src/appboard", Language: sourceindex.LangGo, Name: "go-board"},
	}}
	keyed, _ := sourceindex.WithLanguageKeys(idx, map[string][]string{"src/appboard": {"other"}})
	ts := sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
		"src/appboard": {Path: "src/appboard", Language: sourceindex.LangTypeScript, Name: "ts-board"},
	}}
	tsKeyed, _ := sourceindex.WithLanguageKeys(ts, nil)
	for k, v := range tsKeyed.Packages {
		keyed.Packages[k] = v
	}
	if len(keyed.Packages) != 2 {
		t.Fatalf("want 2 packages, got %v", keyed.Packages)
	}
	if keyed.Packages["go:src/appboard"].Name != "go-board" {
		t.Fatalf("go package dropped: %v", keyed.Packages)
	}
	if keyed.Packages["typescript:src/appboard"].Name != "ts-board" {
		t.Fatalf("ts package dropped: %v", keyed.Packages)
	}
}
