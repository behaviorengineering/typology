package assemblygraph

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// Container cases name how an importer uses a container it imports.
const (
	// CaseLocator marks an importer that calls a global accessor, which
	// reads a package-level instance back out of the container.
	CaseLocator = "locator"
	// CaseRoot marks an importer that creates the container or registers
	// services into it.
	CaseRoot = "root"
	// CaseParameter marks an importer that uses only the container's types,
	// such as a *Runtime parameter or field.
	CaseParameter = "parameter"
)

// AdvisoryWholeRuntime is the advisory on a parameter edge: the importer
// takes the whole runtime where it needs only some of its services.
const AdvisoryWholeRuntime = "whole_runtime"

// PrecisionSyntax marks a case read from the syntax tree alone.
const PrecisionSyntax = "syntax"

// PrecisionTyped marks a parameter edge whose advisory fields came from the
// type checker. Root and locator cases are always read from the syntax tree.
const PrecisionTyped = "typed"

// constructorPrefix is the prefix of a container constructor such as NewRuntime.
const constructorPrefix = "New"

// creatorNames are functions that build a container or install its
// package-level instance. An importer that calls one is the composition root.
var creatorNames = map[string]struct{}{
	"Init": {}, constructorPrefix: {}, "SetDefault": {}, "Boot": {}, "Bootstrap": {},
}

// registrationNames are functions that register services into a container
// or run functions with services from it, as fx.Provide and fx.Invoke do.
var registrationNames = map[string]struct{}{
	nameProvide: {}, "Invoke": {}, "Run": {}, "Register": {}, "Singleton": {},
}

// containerJudgement is what typology reads from how one importer uses one
// container.
type containerJudgement struct {
	Case      string
	Accessors []string
	Fields    []string
}

// judgeContainerUse gives an edge into a container its case from the names
// the importer uses. A creator makes it a root; otherwise an accessor makes
// it a locator; otherwise a registration call makes it a root; otherwise a
// type makes it a parameter. Any other names, such as error variables or a
// readiness check, leave it without a case.
func judgeContainerUse(use sourceindex.ImportUse, accessors []string) containerJudgement {
	isAccessor := map[string]struct{}{}
	for _, name := range accessors {
		isAccessor[name] = struct{}{}
	}
	var called []string
	creates, registers := false, false
	for _, name := range use.Names {
		switch {
		case isCreator(name):
			creates = true
		case hasName(isAccessor, name):
			called = append(called, name)
		case hasName(registrationNames, name):
			registers = true
		}
	}
	switch {
	case creates:
		return containerJudgement{Case: CaseRoot}
	case len(called) > 0:
		sort.Strings(called)
		return containerJudgement{Case: CaseLocator, Accessors: called}
	case registers:
		return containerJudgement{Case: CaseRoot}
	case len(use.Types) > 0:
		return containerJudgement{Case: CaseParameter, Fields: fieldsRead(use)}
	}
	return containerJudgement{}
}

// judgeGoContainerUse judges a Go importer of a first-party container. When
// the container's package keeps a framework container, an accessor counts only
// if it hands out the container or its services, and handing over the bare
// container doesn't count in code that only registers services in it.
func judgeGoContainerUse(use sourceindex.ImportUse, tgt sourceindex.PackageEvidence) containerJudgement {
	if tgt.ContainerSigns == nil {
		return judgeContainerUse(use, tgt.GlobalAccessors)
	}
	var accessors []string
	registers := false
	for _, name := range tgt.GlobalAccessors {
		switch tgt.ContainerSigns.Accessors[name] {
		case sourceindex.HandsOutOther:
			continue
		case sourceindex.HandsOutContainer:
			if slices.Contains(use.WiresOnly, name) {
				registers = true
				continue
			}
		}
		accessors = append(accessors, name)
	}
	j := judgeContainerUse(use, accessors)
	if registers && j.Case != CaseLocator {
		return containerJudgement{Case: CaseRoot}
	}
	return j
}

// startsGoProgram reports a Go package that starts the program: an entrypoint
// or a command.
func startsGoProgram(role string) bool {
	return role == sourceindex.RoleEntrypoint || role == sourceindex.RoleCLI
}

// isCreator reports Init, New, SetDefault, Boot, Bootstrap, and New followed
// by an exported name, such as NewRuntime.
func isCreator(name string) bool {
	if hasName(creatorNames, name) {
		return true
	}
	rest, ok := strings.CutPrefix(name, constructorPrefix)
	if !ok || rest == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsUpper(r)
}

func hasName(set map[string]struct{}, name string) bool {
	_, ok := set[name]
	return ok
}

// fieldsRead returns the fields the importer reads through the container's
// types, sorted and without repeats.
func fieldsRead(use sourceindex.ImportUse) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, fields := range use.Fields {
		for _, f := range fields {
			if _, ok := seen[f]; ok {
				continue
			}
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// containerEdge is the case-based judgement of one edge into a container.
type containerEdge struct {
	judged         bool
	containerCase  string
	advisory       string
	advisoryFields []string
	precision      string
	wrongWay       bool
	reason         string
}

// judgeContainerEdge judges an edge from a Go, Python or TypeScript importer
// into a container by how the importer uses it. Only a locator edge counts
// as wrong-way, whatever the layers of its ends. The caller leaves out an edge
// with a contract at either end or an unknown container. It returns judged false when the importer's
// names can't be read: a dot import, or an import the evidence did not
// record.
func judgeContainerEdge(src sourceindex.PackageEvidence, srcRole, dest string, tgt sourceindex.PackageEvidence) containerEdge {
	use, ok := importUseFor(src.ImportUses, dest, src.Language)
	if !ok || use.Dot {
		return containerEdge{}
	}
	var j containerJudgement
	reads := "reads container"
	switch src.Language {
	case sourceindex.LangGo:
		j = judgeGoContainerUse(use, tgt)
		if j.Case == CaseLocator && startsGoProgram(srcRole) {
			// Start-up code takes the finished application out of the
			// container, which is what a composition root is for.
			j = containerJudgement{Case: CaseRoot}
		}
		reads = "calls container accessor"
	case sourceindex.LangTypeScript:
		j = judgeTSContainerUse(use, tgt)
	case sourceindex.LangPython:
		j = judgePyContainerUse(use, tgt)
	default:
		return containerEdge{}
	}
	out := containerEdge{judged: true, containerCase: j.Case}
	if j.Case == "" {
		return out
	}
	out.precision = PrecisionSyntax
	switch j.Case {
	case CaseParameter:
		out.advisory = AdvisoryWholeRuntime
		out.advisoryFields = j.Fields
		if use.Typed {
			out.precision = PrecisionTyped
		}
	case CaseLocator:
		out.wrongWay = true
		out.reason = fmt.Sprintf("%s %s %s", srcRole, reads, strings.Join(j.Accessors, ", "))
	}
	return out
}

// isPyEntrypointContainer reports a Python package that wins the entrypoint
// role, because it has a main module, and still carries the container
// modifier, such as a top-level package that holds both the dependency
// injector and the application factory. Its importers are judged like the
// importers of a container, so a call to its accessor is a locator.
func isPyEntrypointContainer(role string, ev sourceindex.PackageEvidence, hasContainerModifier bool) bool {
	return role == sourceindex.RoleEntrypoint && hasContainerModifier && ev.Language == sourceindex.LangPython
}

// importUseFor finds the importer's record for dest under any of its keys.
func importUseFor(uses map[string]sourceindex.ImportUse, dest, language string) (sourceindex.ImportUse, bool) {
	for _, k := range pathAliases(dest, language) {
		if use, ok := uses[k]; ok {
			return use, true
		}
	}
	return sourceindex.ImportUse{}, false
}
