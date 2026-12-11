package sourceindex_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestCollectTypeScriptSymbolFacts_fixture(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "typescript_symbols"))
	if err != nil {
		t.Fatal(err)
	}
	facts, err := sourceindex.CollectTypeScriptSymbolFacts(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) == 0 {
		t.Fatal("expected symbol facts")
	}
	var (
		injectExt        bool
		nestInjectExt    bool
		implementsExt    bool
		sessionTitle     bool
		widgetTitle      bool
		computedInferred bool
	)
	for _, f := range facts {
		switch {
		case f.Kind == sourceindex.SymbolKindInject && f.Confidence == sourceindex.SymbolConfidenceExtracted && f.Identifier == "ServiceToken":
			injectExt = true
		case f.Kind == sourceindex.SymbolKindInject && f.Confidence == sourceindex.SymbolConfidenceExtracted && f.Identifier == "OrdersRepository":
			nestInjectExt = true
		case f.Kind == sourceindex.SymbolKindImplements && f.Confidence == sourceindex.SymbolConfidenceExtracted && f.Identifier == "LabelPart":
			implementsExt = true
		case f.Kind == sourceindex.SymbolKindMemberAccess && f.Object == "session" && f.Member == "title" && f.Confidence == sourceindex.SymbolConfidenceExtracted:
			sessionTitle = true
		case f.Kind == sourceindex.SymbolKindMemberAccess && f.Object == "widget" && f.Member == "title" && f.Confidence == sourceindex.SymbolConfidenceExtracted:
			widgetTitle = true
		case f.Kind == sourceindex.SymbolKindInject && f.Confidence == sourceindex.SymbolConfidenceInferred:
			computedInferred = true
		}
	}
	missing := []string{}
	if !injectExt {
		missing = append(missing, "EXTRACTED inject ServiceToken")
	}
	if !nestInjectExt {
		missing = append(missing, "EXTRACTED Inject OrdersRepository")
	}
	if !implementsExt {
		missing = append(missing, "EXTRACTED implements LabelPart")
	}
	if !sessionTitle {
		missing = append(missing, "EXTRACTED session.title")
	}
	if !widgetTitle {
		missing = append(missing, "EXTRACTED widget.title")
	}
	if !computedInferred {
		missing = append(missing, "INFERRED inject")
	}
	if len(missing) > 0 {
		t.Fatalf("missing facts: %s\nall: %+v", slices.Compact(missing), facts)
	}
}
