package sourceindex

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

func TestScanTypeScriptPackage_fileBudgetFailClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, "big.ts")
	if err := os.WriteFile(path, []byte("export const n = 1234567890\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tsLang := typescript.Language()
	tsxLang := tsx.Language()
	_, _, err := scanTypeScriptPackage(
		context.Background(),
		root,
		typescriptPkg{RelPath: "src", AbsDir: src, Name: "src", Files: []string{"big.ts"}},
		tsLang,
		tsxLang,
		gts.NewParser(tsLang),
		gts.NewParser(tsxLang),
		false,
		8,
	)
	if err == nil {
		t.Fatal("expected size budget error")
	}
	code, ok := terrors.CodeOf(err)
	if !ok || code != terrors.CodeFailedPrecondition {
		t.Fatalf("code=%v ok=%v err=%v", code, ok, err)
	}
}
