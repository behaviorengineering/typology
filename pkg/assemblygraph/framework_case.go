package assemblygraph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// digContainerType is dig's container type.
const digContainerType = "Container"

// frameworkWiring maps each framework to the calls that wire a container:
// creating it, or registering and invoking providers in it. A package that
// makes one of them is a composition root.
var frameworkWiring = map[string]map[string]struct{}{
	sourceindex.FrameworkFx: {
		"New": {}, nameProvide: {}, "Invoke": {}, "Options": {}, "Module": {}, "Supply": {},
		"Decorate": {}, "Replace": {}, "Annotate": {}, "Populate": {}, "Extract": {}, "Error": {},
	},
	sourceindex.FrameworkWire: {
		"Build": {}, "NewSet": {}, "Bind": {}, "Struct": {}, "Value": {}, "InterfaceValue": {}, "FieldsOf": {},
	},
	sourceindex.FrameworkDig: {
		constructorPrefix: {},
	},
}

// judgeFrameworkUse gives an edge into a framework its case. A wiring call
// makes it a root. For dig, keeping a *dig.Container and invoking it outside
// the code that registers services makes it a locator; a package that is only
// handed one is a parameter. Any other use of the framework's types, such as fx.In
// or an fx.Lifecycle argument, makes it a parameter. Framework parameters
// carry no advisory: a package that receives fx.In receives only the
// services it names, which is what the advisory asks for.
func judgeFrameworkUse(framework string, use sourceindex.ImportUse) containerJudgement {
	wiring := frameworkWiring[framework]
	for _, name := range use.Names {
		if hasName(wiring, name) {
			return containerJudgement{Case: CaseRoot}
		}
	}
	if framework == sourceindex.FrameworkDig && use.StoredFetch {
		if methods := use.Fields[digContainerType]; len(methods) > 0 {
			called := append([]string(nil), methods...)
			sort.Strings(called)
			return containerJudgement{Case: CaseLocator, Accessors: called}
		}
	}
	if len(use.Types) > 0 {
		return containerJudgement{Case: CaseParameter}
	}
	return containerJudgement{}
}

// frameworkEdge judges an edge from a Go, Python or TypeScript package into
// a framework node. A Python or TypeScript entrypoint that looks services up
// is a root, and so is a Go entrypoint or command. Only a locator counts as wrong-way, and never from an unknown
// or contract package.
func frameworkEdge(framework string, src sourceindex.PackageEvidence, srcRole string, use sourceindex.ImportUse) containerEdge {
	j := judgeFrameworkUse(framework, use)
	format := "%s calls %s on a *dig.Container it did not create"
	switch src.Language {
	case sourceindex.LangTypeScript, sourceindex.LangPython:
		if src.Language == sourceindex.LangTypeScript {
			j = judgeTSFrameworkUse(framework, use, src.NestModuleWiring)
		} else {
			j = judgePyFrameworkUse(framework, use)
		}
		format = "%s calls %s on a container it did not wire"
		if j.Case == CaseLocator && srcRole == sourceindex.RoleEntrypoint {
			// An entrypoint that resolves its services is the composition
			// root: tsyringe and injector resolve injectable classes nobody
			// registered.
			j = containerJudgement{Case: CaseRoot}
		}
	default:
		if j.Case == CaseLocator && startsGoProgram(srcRole) {
			j = containerJudgement{Case: CaseRoot}
		}
	}
	out := containerEdge{judged: true, containerCase: j.Case}
	if j.Case == "" {
		return out
	}
	out.precision = PrecisionSyntax
	if j.Case == CaseLocator && !isUnknown(srcRole) && !isContract(srcRole) {
		out.wrongWay = true
		out.reason = fmt.Sprintf(format, srcRole, strings.Join(j.Accessors, ", "))
	}
	return out
}

// addFrameworkNodes adds one external container node for each framework a
// Go, Python or TypeScript package uses, and an edge from each importer,
// judged by the names it uses. Importers that only dot-import a framework
// get an edge without a case, and a web framework import that uses no
// container name, such as NestJS routes or FastAPI(), gets no edge. Each importer is listed under its import graph key from keyByID,
// the form ImportedBy uses.
func addFrameworkNodes(nodes []Node, edges []Edge, evByID map[string]sourceindex.PackageEvidence, keyByID map[string]string) ([]Node, []Edge) {
	importers := map[string][]string{} // framework key -> importer ids
	pathByKey := map[string]string{}
	for i := range nodes {
		n := &nodes[i]
		src := evByID[n.ID]
		uses := src.FrameworkUses
		if len(uses) == 0 {
			continue
		}
		frameworks := make([]string, 0, len(uses))
		for fw := range uses {
			frameworks = append(frameworks, fw)
		}
		sort.Strings(frameworks)
		for _, fw := range frameworks {
			use := uses[fw]
			if !drawsFrameworkEdge(src.Language, fw, use) {
				continue
			}
			tgtKey := frameworkKey(src.Language, fw)
			pathByKey[tgtKey] = fw
			tgtID := NormalizeID(tgtKey)
			var ce containerEdge
			if !use.Dot {
				ce = frameworkEdge(fw, src, n.Role, use)
			}
			edges = append(edges, Edge{
				ID:             n.ID + "__" + tgtID,
				Source:         n.ID,
				Target:         tgtID,
				WrongWay:       ce.wrongWay,
				WrongWayReason: ce.reason,
				Unclassified:   !isContract(n.Role) && isUnknown(n.Role),
				Contract:       isContract(n.Role),
				ContainerCase:  ce.containerCase,
				Precision:      ce.precision,
			})
			n.Imports = append(n.Imports, tgtKey)
			sort.Strings(n.Imports)
			n.OutDegree++
			importers[tgtKey] = append(importers[tgtKey], keyByID[n.ID])
		}
	}
	keys := make([]string, 0, len(importers))
	for key := range importers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		by := importers[key]
		sort.Strings(by)
		nodes = append(nodes, Node{
			ID:         NormalizeID(key),
			Path:       pathByKey[key],
			InDegree:   len(by),
			ImportedBy: by,
			IsLeaf:     true,
			Role:       sourceindex.RoleContainer,
			Layer:      roleLayer(sourceindex.RoleContainer),
			External:   true,
		})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	return nodes, edges
}

// drawsFrameworkEdge reports whether an import of a framework gets an edge:
// a web framework import does only when it uses a container name.
func drawsFrameworkEdge(language, framework string, use sourceindex.ImportUse) bool {
	switch language {
	case sourceindex.LangTypeScript:
		return drawsTSFrameworkEdge(framework, use)
	case sourceindex.LangPython:
		return drawsPyFrameworkEdge(framework, use)
	}
	return true
}

// frameworkKey is a framework's package key in the importer's language,
// such as go:go.uber.org/fx or typescript:inversify, in the form node
// imports use.
func frameworkKey(language, path string) string {
	if language == "" {
		language = sourceindex.LangGo
	}
	return language + ":" + path
}
