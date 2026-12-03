package symbols_test

import (
	"path/filepath"
	"testing"

	"github.com/behaviorengineering/typology/pkg/symbols"
)

func TestBuild_typescriptSymbolsFixture(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "typescript_symbols"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := symbols.Build(symbols.BuildOptions{RepoRoot: repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Facts) == 0 {
		t.Fatal("expected facts")
	}
}

func TestBuild_emptyRoot(t *testing.T) {
	_, err := symbols.Build(symbols.BuildOptions{RepoRoot: ""})
	if err == nil {
		t.Fatal("expected error")
	}
}
