package sourceindex

import (
	"go/ast"
	"regexp"
	"sort"
	"strings"
)

// generatedHeader is Go's convention for generated files
// (https://go.dev/s/generatedcode); the group holds the generator text.
var generatedHeader = regexp.MustCompile(`^// Code generated (.*) DO NOT EDIT\.$`)

// versionSuffix trims a module major-version element such as /v2.
var versionSuffix = regexp.MustCompile(`/v[0-9]+$`)

// contractGenerators are the generators whose output is an API contract:
// message types, client stubs and server interfaces generated from a schema.
// Other generated code (ORM models, mocks, enum strings, Wire injectors) is
// not a contract and is classified like hand-written code.
var contractGenerators = map[string]struct{}{
	"protoc-gen-go":         {},
	"protoc-gen-go-grpc":    {},
	"protoc-gen-connect-go": {},
	"protoc-gen-twirp":      {},
	"go-swagger":            {},
	"oapi-codegen":          {},
	"gqlgen":                {},
}

// generatorName returns the generator named in a file's generated header, or
// "" when the file is hand-written. "by protoc-gen-go." gives protoc-gen-go;
// "by github.com/oapi-codegen/oapi-codegen/v2 version v2.4.1" gives
// oapi-codegen.
func generatorName(f *ast.File) string {
	if !ast.IsGenerated(f) {
		return ""
	}
	var header []string
	for _, group := range f.Comments {
		if group.Pos() > f.Package {
			break
		}
		header = append(header, commentTexts(group)...)
	}
	return generatorIn(header)
}

// generatorIn returns the generator named in the comments above a generated
// file's package clause.
func generatorIn(comments []string) string {
	for _, c := range comments {
		m := generatedHeader.FindStringSubmatch(c)
		if m == nil {
			continue
		}
		fields := strings.Fields(m[1])
		if len(fields) < 2 || fields[0] != "by" {
			return ""
		}
		name := strings.TrimRight(fields[1], ".,;:")
		name = versionSuffix.ReplaceAllString(name, "")
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		return name
	}
	return ""
}

// contractTally counts a package's production files and those written by an
// API contract generator.
type contractTally struct {
	files      int
	contract   int
	generators map[string]struct{}
}

// add counts one Go file by the generator its header names, or "".
func (t *contractTally) add(name string) {
	if _, ok := contractGenerators[name]; !ok {
		name = ""
	}
	t.addGenerator(name)
}

// addGenerator counts one file, written by the named contract generator, or
// by hand when generator is empty.
func (t *contractTally) addGenerator(generator string) {
	t.files++
	if generator != "" {
		t.contract++
		t.generators[generator] = struct{}{}
	}
}

// result reports a generated contract when at least half of the files come
// from a contract generator, so one hand-written scaffold file beside the
// generated ones (go-swagger's configure_x.go) keeps the package a contract.
func (t *contractTally) result() (bool, []string) {
	if t.contract == 0 || t.contract*2 < t.files {
		return false, nil
	}
	out := make([]string, 0, len(t.generators))
	for g := range t.generators {
		out = append(out, g)
	}
	sort.Strings(out)
	return true, out
}

// constructorShapes records exported interfaces and the types exported New*
// functions return, to find a constructor that hands out its own interface.
type constructorShapes struct {
	interfaces map[string]struct{}
	results    map[string]struct{}
}

func (c *constructorShapes) noteFunc(name string, results []goTypeShape) {
	if !strings.HasPrefix(name, constructorNew) {
		return
	}
	for _, r := range results {
		if r.pkg == "" && r.name != "" && !r.pointer {
			c.results[r.name] = struct{}{}
		}
	}
}

func (c *constructorShapes) returnsOwnInterface() bool {
	for name := range c.results {
		if _, ok := c.interfaces[name]; ok {
			return true
		}
	}
	return false
}
