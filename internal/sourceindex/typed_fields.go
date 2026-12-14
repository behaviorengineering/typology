package sourceindex

import (
	"context"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"sort"

	"golang.org/x/tools/go/packages"

	"github.com/behaviorengineering/typology/internal/gorepo"
	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// Reasons a package keeps the syntax result after the typed pass.
const (
	FallbackTypeErrors     = "type errors"
	FallbackOtherPlatform  = "files another platform builds"
	FallbackLoadFailed     = "load failed"
	FallbackNotTypeChecked = "not type-checked"
)

// typedLoadMode asks go/packages for each package's files, syntax trees and
// type information. Dependencies come from export data.
const typedLoadMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
	packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo

// TypedReport says how the typed pass went across the scanned Go packages.
type TypedReport struct {
	// Typed counts packages whose import fields came from the type checker.
	Typed int
	// Fallback counts packages that kept the syntax result, by reason.
	Fallback map[string]int
	// LoadError is the first module load that failed, when one did.
	LoadError string
}

// FallbackTotal is the number of packages that kept the syntax result.
func (r TypedReport) FallbackTotal() int {
	total := 0
	for _, n := range r.Fallback {
		total += n
	}
	return total
}

func (r *TypedReport) fallBack(reason string) {
	if r.Fallback == nil {
		r.Fallback = map[string]int{}
	}
	r.Fallback[reason]++
}

// typedPackage is one package's type-checked selectors, keyed by the
// repository path of the imported package, then by the imported type name.
type typedPackage struct {
	fields   map[string]map[string]map[string]struct{}
	fallback string
}

// ApplyTypedFields loads every module with the type checker and replaces
// the syntax-read Fields of each import with the fields and methods the
// type checker resolved, marking those imports Typed. A package the type
// checker can't fully vouch for, because it has errors or files only
// another platform builds, keeps its syntax result. A failed load never
// fails the harvest; the report says which packages fell back and why.
func ApplyTypedFields(ctx context.Context, idx Index, repoRoot string, modules []gorepo.Module) (Index, TypedReport, error) {
	if ctx == nil {
		return idx, TypedReport{}, terrors.New(terrors.CodeInvalid, "sourceindex.ApplyTypedFields", "context is required")
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return idx, TypedReport{}, terrors.Wrap(err, terrors.CodeInvalid, "sourceindex.ApplyTypedFields", "abs repo").
			With("repo", repoRoot)
	}
	if resolved, err := filepath.EvalSymlinks(absRepo); err == nil {
		absRepo = resolved
	}
	var report TypedReport
	typed := map[string]typedPackage{}
	for _, mod := range modules {
		if err := ctx.Err(); err != nil {
			return idx, report, terrors.Wrap(err, terrors.CodeCanceled, "sourceindex.ApplyTypedFields", "canceled")
		}
		loaded, err := loadTyped(ctx, absRepo, mod.Dir)
		if err != nil {
			if report.LoadError == "" {
				report.LoadError = err.Error()
			}
			continue
		}
		for rel, tp := range loaded {
			typed[rel] = tp
		}
	}
	for rel, ev := range idx.Packages {
		if ev.Language != LangGo {
			continue
		}
		tp, ok := typed[rel]
		switch {
		case !ok && report.LoadError != "":
			report.fallBack(FallbackLoadFailed)
			continue
		case !ok:
			report.fallBack(FallbackNotTypeChecked)
			continue
		case tp.fallback != "":
			report.fallBack(tp.fallback)
			continue
		}
		ev.ImportUses = withTypedFields(ev.ImportUses, tp.fields)
		idx.Packages[rel] = ev
		report.Typed++
	}
	return idx, report, nil
}

// withTypedFields replaces each import's Fields with the type checker's and
// marks it Typed, so an import with no field reads still says the list was
// checked.
func withTypedFields(uses map[string]ImportUse, fields map[string]map[string]map[string]struct{}) map[string]ImportUse {
	if len(uses) == 0 {
		return uses
	}
	out := make(map[string]ImportUse, len(uses))
	for rel, use := range uses {
		use.Fields = nil
		for typeName, selectors := range fields[rel] {
			if use.Fields == nil {
				use.Fields = map[string][]string{}
			}
			use.Fields[typeName] = sortedOrNil(selectors)
		}
		use.Typed = true
		out[rel] = use
	}
	return out
}

// loadTyped type-checks one module and returns, for each package by
// repository path, the selectors it reads through types of other
// first-party packages.
func loadTyped(ctx context.Context, absRepo, moduleRoot string) (map[string]typedPackage, error) {
	cfg := &packages.Config{
		Context: ctx,
		Mode:    typedLoadMode,
		Dir:     moduleRoot,
		// Isolate each module from an enclosing workspace, as go list does.
		Env: append(os.Environ(), "GOWORK=off"),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, terrors.Wrap(err, terrors.CodeUnavailable, "sourceindex.loadTyped", "load packages").
			With("dir", moduleRoot)
	}
	repoPaths := map[string]string{} // import path -> repository path
	rels := make([]string, len(pkgs))
	for i, p := range pkgs {
		rel, ok := typedPackageRel(absRepo, p)
		if !ok {
			continue
		}
		rels[i] = rel
		repoPaths[p.PkgPath] = rel
	}
	out := map[string]typedPackage{}
	for i, p := range pkgs {
		if rels[i] == "" {
			continue
		}
		out[rels[i]] = typedSelectors(p, repoPaths)
	}
	return out, nil
}

func typedPackageRel(absRepo string, p *packages.Package) (string, bool) {
	files := p.GoFiles
	if len(files) == 0 {
		files = p.CompiledGoFiles
	}
	if len(files) == 0 {
		return "", false
	}
	rel, err := packageRel(absRepo, filepath.Dir(files[0]))
	if err != nil {
		return "", false
	}
	return rel, true
}

// typedSelectors collects every field read and method call the package
// makes through a named type declared in another first-party package.
func typedSelectors(p *packages.Package, repoPaths map[string]string) typedPackage {
	// Only the package's own errors count. IllTyped is also set when any
	// dependency has errors, such as generated code missing from a checkout,
	// and the package's own selections still resolve.
	if len(p.Errors) > 0 || p.TypesInfo == nil {
		return typedPackage{fallback: FallbackTypeErrors}
	}
	if hasOtherPlatformFiles(p) {
		return typedPackage{fallback: FallbackOtherPlatform}
	}
	fields := map[string]map[string]map[string]struct{}{}
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			x, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			sel, ok := p.TypesInfo.Selections[x]
			if !ok {
				return true
			}
			named, ok := declaringType(sel)
			if !ok {
				return true
			}
			obj := named.Obj()
			if obj.Pkg() == nil || obj.Pkg().Path() == p.PkgPath {
				return true
			}
			rel, ok := repoPaths[obj.Pkg().Path()]
			if !ok {
				return true
			}
			byType := fields[rel]
			if byType == nil {
				byType = map[string]map[string]struct{}{}
				fields[rel] = byType
			}
			addName(byType, obj.Name(), sel.Obj().Name())
			return true
		})
	}
	return typedPackage{fields: fields}
}

// hasOtherPlatformFiles reports whether the package has files that another
// platform builds, which the scan reads but the type checker never sees.
func hasOtherPlatformFiles(p *packages.Package) bool {
	if len(p.IgnoredFiles) == 0 {
		return false
	}
	dir := filepath.Dir(p.IgnoredFiles[0])
	names := make([]string, 0, len(p.IgnoredFiles))
	for _, f := range p.IgnoredFiles {
		names = append(names, filepath.Base(f))
	}
	sort.Strings(names)
	variants, err := gorepo.PlatformVariants(dir, names)
	return err != nil || len(variants) > 0
}

// declaringType returns the named type that declares the selected field or
// method, following embedded fields, so s.Store on a struct that embeds
// *rt.Runtime names rt.Runtime.
func declaringType(sel *types.Selection) (*types.Named, bool) {
	t := sel.Recv()
	index := sel.Index()
	for _, i := range index[:len(index)-1] {
		st, ok := derefNamed(t).Underlying().(*types.Struct)
		if !ok || i >= st.NumFields() {
			return nil, false
		}
		t = st.Field(i).Type()
	}
	named, ok := types.Unalias(derefNamed(t)).(*types.Named)
	if !ok {
		return nil, false
	}
	return named.Origin(), true
}

func derefNamed(t types.Type) types.Type {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		return types.Unalias(ptr.Elem())
	}
	return t
}
