package sourceindex_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// shapeNode classifies one package of a built index and returns its node.
func shapeNode(t *testing.T, idx sourceindex.Index, graph map[string][]string, pkg string) sourceindex.RoleNode {
	t.Helper()
	for _, n := range sourceindex.BuildRoleTopology(idx, graph).Packages {
		if n.Path == pkg {
			return n
		}
	}
	t.Fatalf("package %s has no role node", pkg)
	return sourceindex.RoleNode{}
}

func wantShape(t *testing.T, n sourceindex.RoleNode, role, candidate, sign string) {
	t.Helper()
	if n.Role != role || n.CandidateRole != candidate {
		t.Errorf("%s: role=%q candidate=%q, want %q and %q; evidence=%v", n.Path, n.Role, n.CandidateRole, role, candidate, n.Evidence)
	}
	if sign != "" && !slices.Contains(n.Evidence, sign) {
		t.Errorf("%s: evidence %v misses %q", n.Path, n.Evidence, sign)
	}
}

// A Go package keeps the dto role with no sign of work in its function
// bodies, is in doubt with one, and loses it with two.
func TestShape_goFunctionBodies(t *testing.T) {
	t.Parallel()
	const row = "type Row struct {\n\tID string `json:\"id\"`\n}\n\ntype Rows struct {\n\tItems []Row `json:\"items\"`\n}\n\n"
	for name, tc := range map[string]struct{ src, role, candidate, sign string }{
		"field setter": {
			row + "func (r *Row) SetID(id string) { r.ID = id }\n",
			sourceindex.RoleDTO, "", "",
		},
		"pure standard library": {
			"import (\n\t\"fmt\"\n\t\"strings\"\n)\n\n" + row + "func (r Row) String() string { return fmt.Sprint(strings.ToUpper(r.ID)) }\n",
			sourceindex.RoleDTO, "", "",
		},
		"one call": {
			"import \"runtime\"\n\n" + row + "func NewRow() Row { return Row{ID: runtime.Version()} }\n",
			sourceindex.RoleUnknown, sourceindex.RoleDTO, "calls:runtime.Version",
		},
		"context only": {
			"import \"context\"\n\n" + row + "func NewRow(_ context.Context) Row { return Row{} }\n",
			sourceindex.RoleUnknown, sourceindex.RoleDTO, "takes_context",
		},
		"context and goroutine": {
			"import \"context\"\n\n" + row + "func Watch(ctx context.Context) { go func() { <-ctx.Done() }() }\n",
			sourceindex.RoleUnknown, "", "",
		},
		"work in a function value": {
			"import (\n\t\"crypto/sha256\"\n\t\"io\"\n\t\"os\"\n)\n\n" + row +
				"var Command = struct{ Run func() }{Run: func() {\n\th := sha256.New()\n\t_, _ = io.Copy(h, os.Stdin)\n}}\n",
			sourceindex.RoleUnknown, "", "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mustWriteTS(t, filepath.Join(root, "go.mod"), "module example.com/mill\n\ngo 1.22\n")
			mustWriteTS(t, filepath.Join(root, "grain", "grain.go"), "package grain\n\n"+tc.src)
			idx, err := sourceindex.Build(root)
			if err != nil {
				t.Fatal(err)
			}
			wantShape(t, shapeNode(t, idx, nil, "grain"), tc.role, tc.candidate, tc.sign)
		})
	}
}

// A Python schema package stays dto with data methods only. A function or
// another method puts it in doubt, and never removes the suspicion.
func TestShape_pythonDoubt(t *testing.T) {
	t.Parallel()
	const model = "from pydantic import BaseModel\n\n\nclass Sack(BaseModel):\n    weight: int\n\n\nclass Load(BaseModel):\n    sacks: int\n"
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":          "[project]\nname = \"mill\"\n",
		"mill/__init__.py":        "",
		"mill/plain/__init__.py":  model + "\n    def to_dict(self):\n        return {}\n",
		"mill/method/__init__.py": model + "\n    def in_store(self):\n        return True\n",
		"mill/helper/__init__.py": model + "\n\ndef serialise_load(load):\n    return {}\n",
	})
	wantShape(t, shapeNode(t, idx, nil, "mill/plain"), sourceindex.RoleDTO, "", "")
	wantShape(t, shapeNode(t, idx, nil, "mill/method"), sourceindex.RoleUnknown, sourceindex.RoleDTO, "method:Load.in_store")
	wantShape(t, shapeNode(t, idx, nil, "mill/helper"), sourceindex.RoleUnknown, sourceindex.RoleDTO, "func:serialise_load")
}

// A main block makes an entrypoint only in a package nothing imports. A
// __main__.py file always does.
func TestBuildPython_importedMainGuard(t *testing.T) {
	t.Parallel()
	const guard = "def run():\n    pass\n\n\nif __name__ == \"__main__\":\n    run()\n"
	idx := buildPythonFiles(t, map[string]string{
		"pyproject.toml":         "[project]\nname = \"mill\"\n\n[project.scripts]\nmill = \"mill.cmd.main:run\"\n",
		"mill/__init__.py":       "",
		"mill/cmd/__init__.py":   "",
		"mill/cmd/main.py":       guard,
		"mill/lib/__init__.py":   guard,
		"mill/tool/__init__.py":  guard,
		"mill/app/__init__.py":   "def start():\n    pass\n",
		"mill/app/__main__.py":   "start = 1\n",
		"mill/store/__init__.py": "from mill.lib import run\nfrom mill.app import start\nfrom mill.cmd.main import run as cmd\n",
	})
	for pkg, want := range map[string]bool{"mill/lib": false, "mill/cmd": true, "mill/tool": true, "mill/app": true} {
		ev := idx.Packages[pkg]
		if ev.HasMain != want {
			t.Errorf("%s HasMain = %v, want %v", pkg, ev.HasMain, want)
		}
		if got := ev.DeliveryHint == sourceindex.DeliveryCLI; got != want {
			t.Errorf("%s DeliveryHint = %q", pkg, ev.DeliveryHint)
		}
	}
}

// A TypeScript package is dto only when it exports a data type and no
// default-exported function, class or component.
func TestShape_typescriptDefaultExport(t *testing.T) {
	t.Parallel()
	const props = "export interface CardProps {\n  title: string\n}\n"
	root := t.TempDir()
	mustWriteTS(t, filepath.Join(root, "package.json"), `{"name":"mill"}`)
	for pkg, src := range map[string]string{
		"types":   props,
		"direct":  props + "export default function Card(p: CardProps) {\n  return p.title\n}\n",
		"named":   props + "const Card = (p: CardProps) => p.title\n\nexport default Card\n",
		"renamed": props + "class Card {}\n\nexport { Card as default }\n",
		"object":  props + "const labels = { title: 'Card' }\n\nexport default labels\n",
	} {
		mustWriteTS(t, filepath.Join(root, "src", pkg, "index.ts"), src)
	}
	idx, graph, err := sourceindex.BuildTypeScript(root)
	if err != nil {
		t.Fatal(err)
	}
	for pkg, dto := range map[string]bool{"types": true, "direct": false, "named": false, "renamed": false, "object": true} {
		n := shapeNode(t, idx, graph, "src/"+pkg)
		if got := n.Role == sourceindex.RoleDTO; got != dto {
			t.Errorf("%s: role %q (evidence %s), want dto=%v", pkg, n.Role, strings.Join(n.Evidence, ","), dto)
		}
	}
}
