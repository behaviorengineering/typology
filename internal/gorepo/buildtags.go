package gorepo

import (
	"go/build/constraint"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	terrors "github.com/behaviorengineering/typology/pkg/errors"
)

// PlatformFile is a Go file that go list left out on this machine but that
// another platform builds.
type PlatformFile struct {
	// Name is the file name inside the package directory.
	Name string
	// Imports are the import paths the file declares.
	Imports []string
}

// knownOS and knownArch mirror the GOOS and GOARCH values go/build treats as
// build tags and file name suffixes.
var (
	knownOS = []string{
		"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js",
		"linux", "nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos",
	}
	knownArch = []string{
		"386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64",
		"mips", "mipsle", "mips64", "mips64le", "mips64p32", "mips64p32le",
		"ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390", "s390x", "sparc", "sparc64", "wasm",
	}
	// The GOOS values in nonUnixOS do not set the unix tag.
	nonUnixOS = map[string]bool{
		"js": true, "nacl": true, "plan9": true, "wasip1": true, "windows": true, "zos": true,
	}
	// Each GOOS key in impliedOS also sets the GOOS tag it maps to.
	impliedOS    = map[string]string{"android": "linux", "illumos": "solaris", "ios": "darwin"}
	knownOSSet   = setOf(knownOS)
	knownArchSet = setOf(knownArch)
)

// PlatformVariants returns the files in ignored, a package's go list
// IgnoredGoFiles, that some GOOS, GOARCH and cgo setting builds without a
// custom tag. A file behind a custom tag such as wireinject or ignore stays
// out, and so does a test file or a file that does not parse.
func PlatformVariants(dir string, ignored []string) ([]PlatformFile, error) {
	var out []PlatformFile
	for _, name := range ignored {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path) //nolint:gosec // the path is a file go list reported inside the package directory.
		if err != nil {
			return nil, terrors.Wrap(err, terrors.CodeUnavailable, "gorepo.PlatformVariants", "read file").
				With("file", path)
		}
		file, ok := parsePlatformFile(name, src)
		if ok {
			out = append(out, file)
		}
	}
	return out, nil
}

// parsePlatformFile reads the file's build constraint and imports, and reports
// whether some platform builds it with no custom tag set.
func parsePlatformFile(name string, src []byte) (PlatformFile, bool) {
	parsed, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return PlatformFile{}, false
	}
	var goBuild constraint.Expr
	var plusBuild []constraint.Expr
	for _, group := range parsed.Comments {
		if group.Pos() >= parsed.Package {
			break
		}
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) && !constraint.IsPlusBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return PlatformFile{}, false
			}
			if constraint.IsGoBuild(c.Text) && goBuild == nil {
				goBuild = expr
			} else if constraint.IsPlusBuild(c.Text) {
				plusBuild = append(plusBuild, expr)
			}
		}
	}
	expr := goBuild
	if expr == nil {
		for _, plus := range plusBuild {
			if expr == nil {
				expr = plus
			} else {
				expr = &constraint.AndExpr{X: expr, Y: plus}
			}
		}
	}
	if !buildsOnSomePlatform(name, expr) {
		return PlatformFile{}, false
	}
	file := PlatformFile{Name: name}
	for _, imp := range parsed.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil {
			file.Imports = append(file.Imports, path)
		}
	}
	return file, true
}

// buildsOnSomePlatform tries every GOOS, GOARCH and cgo setting with every
// custom tag unset. Release tags such as go1.21 count as set.
func buildsOnSomePlatform(name string, expr constraint.Expr) bool {
	for _, goos := range knownOS {
		for _, goarch := range knownArch {
			for _, cgo := range []bool{false, true} {
				has := platformTags(goos, goarch, cgo)
				if !nameMatchesPlatform(name, has) {
					continue
				}
				if expr == nil || expr.Eval(has) {
					return true
				}
			}
		}
	}
	return false
}

// platformTags reports which tags one platform sets, with go/build's aliases:
// android sets linux, illumos sets solaris and ios sets darwin.
func platformTags(goos, goarch string, cgo bool) func(string) bool {
	return func(tag string) bool {
		switch {
		case tag == goos, tag == goarch, tag == impliedOS[goos], tag == "gc":
			return true
		case tag == "cgo":
			return cgo
		case tag == "unix":
			return !nonUnixOS[goos]
		case strings.HasPrefix(tag, "go1."):
			return true
		}
		return false
	}
}

// nameMatchesPlatform applies go/build's file name rule: a _GOOS, _GOARCH or
// _GOOS_GOARCH suffix limits the file to that platform.
func nameMatchesPlatform(name string, has func(string) bool) bool {
	base, _, _ := strings.Cut(name, ".")
	i := strings.Index(base, "_")
	if i < 0 {
		return true
	}
	parts := strings.Split(base[i:], "_")
	if n := len(parts); n > 0 && parts[n-1] == "test" {
		parts = parts[:n-1]
	}
	n := len(parts)
	if n >= 2 && knownOSSet[parts[n-2]] && knownArchSet[parts[n-1]] {
		return has(parts[n-2]) && has(parts[n-1])
	}
	if n >= 1 && (knownOSSet[parts[n-1]] || knownArchSet[parts[n-1]]) {
		return has(parts[n-1])
	}
	return true
}

func setOf(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}
