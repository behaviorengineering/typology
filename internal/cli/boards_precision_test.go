package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/pkg/assemblygraph"
	"github.com/behaviorengineering/typology/pkg/boardregistry"
)

// TestBoardsRegister_precision registers the typed kennel fixture both ways
// and reads the precision of trainer's parameter cable from the board graph.
func TestBoardsRegister_precision(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", "testdata", "typed", "kennel"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TYPOLOGY_CONFIG_DIR", t.TempDir())
	data := t.TempDir()
	t.Setenv("TYPOLOGY_DATA_DIR", data)

	tests := []struct {
		name     string
		flags    []string
		wantLine string
		want     string
	}{
		{name: "typed by default", wantLine: "boards register: precision typed for 7 packages", want: assemblygraph.PrecisionTyped},
		{name: "syntax", flags: []string{"--precision", "syntax"}, wantLine: "boards register: precision syntax (typed load skipped)", want: assemblygraph.PrecisionSyntax},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{repo, "kennel"}, tc.flags...)
			if code := runBoardsRegister(args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.wantLine) {
				t.Fatalf("stdout %q lacks %q", stdout.String(), tc.wantLine)
			}
			paths := boardregistry.Paths{DataDir: data}
			g := readBoardGraph(t, paths.GraphAbs("kennel"))
			if got := trainerPrecision(g); got != tc.want {
				t.Fatalf("trainer cable precision %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBoardsRegister_unknownPrecision(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runBoardsRegister([]string{"repo", "board", "--precision", "fast"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if want := `boards register: --precision must be typed or syntax, not "fast"`; !strings.Contains(stderr.String(), want) {
		t.Fatalf("stderr %q lacks %q", stderr.String(), want)
	}
}

func readBoardGraph(t *testing.T, path string) assemblygraph.Graph {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var g assemblygraph.Graph
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func trainerPrecision(g assemblygraph.Graph) string {
	for _, e := range g.Edges {
		if e.ContainerCase == assemblygraph.CaseParameter && strings.HasSuffix(e.Source, "trainer") {
			return e.Precision
		}
	}
	return ""
}
