package sourceindex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/behaviorengineering/typology/internal/gorepo"
	"github.com/behaviorengineering/typology/internal/meaning"
)

// evidenceDiff is one field of a package's evidence that the two readers fill
// differently.
type evidenceDiff struct {
	pkg, field, ast, tree string
	// incomplete are the package's files that the tree's parser could not read
	// in full.
	incomplete []string
}

// compareGoEvidence builds a repository's index with both readers and returns
// the number of packages and every field that differs.
func compareGoEvidence(t *testing.T, root string, modules []gorepo.Module) (packages int, diffs []evidenceDiff) {
	t.Helper()
	var (
		fromAST, fromTree Index
		astErr, treeErr   error
		readers           []*treeGoReader
		both              sync.WaitGroup
	)
	both.Go(func() { fromAST, astErr = buildInModules(root, modules, newASTGoReader) })
	both.Go(func() {
		shared := meaning.NewGoReader()
		fromTree, treeErr = buildInModules(root, modules, func() goFileReader {
			r := newTreeGoReader(shared)
			readers = append(readers, r)
			return r
		})
	})
	both.Wait()
	if astErr != nil || treeErr != nil {
		t.Fatalf("go/ast: %v, tree: %v", astErr, treeErr)
	}
	if len(fromAST.Packages) != len(fromTree.Packages) {
		t.Fatalf("go/ast has %d packages, tree %d", len(fromAST.Packages), len(fromTree.Packages))
	}
	incomplete := map[string][]string{} // folder -> files
	for _, r := range readers {
		for _, file := range r.incomplete {
			incomplete[filepath.Dir(file)] = append(incomplete[filepath.Dir(file)], filepath.Base(file))
		}
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	for path, want := range fromAST.Packages {
		for _, d := range diffEvidence(want, fromTree.Packages[path]) {
			d.pkg, d.incomplete = path, incomplete[filepath.Join(root, filepath.FromSlash(path))]
			diffs = append(diffs, d)
		}
	}
	return len(fromAST.Packages), diffs
}

// diffEvidence compares every field, so a new one is covered without a change here.
func diffEvidence(want, have PackageEvidence) []evidenceDiff {
	var out []evidenceDiff
	a, b := reflect.ValueOf(want), reflect.ValueOf(have)
	for i := range a.NumField() {
		field := a.Type().Field(i)
		if field.Name == "importUses" {
			continue // the readers' own working state, cleared before the index is returned.
		}
		if field.Name == "serviceBagImports" {
			if !reflect.DeepEqual(want.serviceBagImports, have.serviceBagImports) {
				out = append(out, evidenceDiff{field: field.Name, ast: asJSON(want.serviceBagImports), tree: asJSON(have.serviceBagImports)})
			}
			continue
		}
		if x, y := a.Field(i).Interface(), b.Field(i).Interface(); !reflect.DeepEqual(x, y) {
			out = append(out, evidenceDiff{field: field.Name, ast: asJSON(x), tree: asJSON(y)})
		}
	}
	return out
}

func asJSON(v any) string {
	out, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(out)
}

func TestGoEvidence_sameFromSharedTree(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if packages := checkGoEvidence(t, root, nil); packages < 20 {
		t.Errorf("compared %d packages, want the whole repository", packages)
	}
}

// TYPOLOGY_EVIDENCE_REPO names a checkout to compare, and
// TYPOLOGY_EVIDENCE_MODULES its Go module folders, separated by commas.
func TestGoEvidence_sameInCheckout(t *testing.T) {
	root := os.Getenv("TYPOLOGY_EVIDENCE_REPO")
	if root == "" {
		t.Skip("set TYPOLOGY_EVIDENCE_REPO to compare a checkout")
	}
	var modules []string
	if list := os.Getenv("TYPOLOGY_EVIDENCE_MODULES"); list != "" {
		modules = strings.Split(list, ",")
	}
	t.Logf("compared %d packages", checkGoEvidence(t, root, modules))
}

// partReader reads only the packages in folders, without the files in skip.
type partReader struct {
	goFileReader
	folders, skip map[string]bool
}

func (r partReader) read(file string, src []byte, scan *goScan) error {
	if !r.folders[filepath.Dir(file)] || r.skip[file] {
		return nil
	}
	return r.goFileReader.read(file, src, scan)
}

// diffWithoutIncomplete compares the packages behind diffs again without the
// files that the tree's parser could not read in full.
func diffWithoutIncomplete(t *testing.T, root string, modules []gorepo.Module, diffs []evidenceDiff) []evidenceDiff {
	t.Helper()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	part := partReader{folders: map[string]bool{}, skip: map[string]bool{}}
	for _, d := range diffs {
		folder := filepath.Join(root, filepath.FromSlash(d.pkg))
		part.folders[folder] = len(d.incomplete) > 0
		for _, file := range d.incomplete {
			part.skip[filepath.Join(folder, file)] = true
		}
	}
	shared := meaning.NewGoReader()
	index := func(newReader func() goFileReader) Index {
		idx, err := buildInModules(root, modules, func() goFileReader {
			one := part
			one.goFileReader = newReader()
			return one
		})
		if err != nil {
			t.Fatal(err)
		}
		return idx
	}
	fromAST, fromTree := index(newASTGoReader), index(func() goFileReader { return newTreeGoReader(shared) })
	var out []evidenceDiff
	for path, want := range fromAST.Packages {
		for _, d := range diffEvidence(want, fromTree.Packages[path]) {
			d.pkg = path
			out = append(out, d)
		}
	}
	return out
}

// checkGoEvidence fails on every difference that a file the tree's parser could
// not read in full does not explain.
func checkGoEvidence(t *testing.T, root string, modules []string) int {
	t.Helper()
	resolved, err := gorepo.ResolveModules(root, modules, "")
	if err != nil {
		t.Fatal(err)
	}
	packages, diffs := compareGoEvidence(t, root, resolved)
	for _, d := range diffs {
		report := t.Errorf
		if len(d.incomplete) > 0 {
			report = t.Logf
		}
		report("DIFF %s: %s (incomplete %v)\n go/ast %s\n tree   %s", d.pkg, d.field, d.incomplete, d.ast, d.tree)
	}
	if len(diffs) > 0 {
		for _, d := range diffWithoutIncomplete(t, root, resolved, diffs) {
			t.Errorf("DIFF %s: %s without the incomplete files\n go/ast %s\n tree   %s", d.pkg, d.field, d.ast, d.tree)
		}
	}
	return packages
}
