package assemblygraph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// digContainerType is dig's container type. A package that holds one it
// didn't create and calls its methods is a service locator.
const digContainerType = "Container"

// frameworkWiring maps each framework to the calls that wire a container:
// creating it, or registering and invoking providers in it. A package that
// makes one of them is a composition root.
var frameworkWiring = map[string]map[string]struct{}{
	sourceindex.FrameworkFx: {
		"New": {}, "Provide": {}, "Invoke": {}, "Options": {}, "Module": {}, "Supply": {},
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
// makes it a root. For dig, holding a *dig.Container and calling its methods
// makes it a locator. Any other use of the framework's types, such as fx.In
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
	if framework == sourceindex.FrameworkDig {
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

// frameworkEdge judges an edge from a Go package into a framework node. Only
// a locator counts as wrong-way, and never from an unknown or contract
// package.
func frameworkEdge(framework, srcRole string, use sourceindex.ImportUse) containerEdge {
	j := judgeFrameworkUse(framework, use)
	out := containerEdge{judged: true, containerCase: j.Case}
	if j.Case == "" {
		return out
	}
	out.precision = PrecisionSyntax
	if j.Case == CaseLocator && !isUnknown(srcRole) && !isContract(srcRole) {
		out.wrongWay = true
		out.reason = fmt.Sprintf("%s calls %s on a *dig.Container it did not create", srcRole, strings.Join(j.Accessors, ", "))
	}
	return out
}

// addFrameworkNodes adds one external container node for each framework a
// Go package uses, and an edge from each importer, judged by the names it
// uses. Importers that only dot-import a framework get an edge without a
// case. Each importer is listed under its import graph key from keyByID,
// the form ImportedBy uses.
func addFrameworkNodes(nodes []Node, edges []Edge, evByID map[string]sourceindex.PackageEvidence, keyByID map[string]string) ([]Node, []Edge) {
	importers := map[string][]string{} // framework -> importer ids
	for i := range nodes {
		n := &nodes[i]
		uses := evByID[n.ID].FrameworkUses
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
			tgtKey := frameworkKey(fw)
			tgtID := NormalizeID(tgtKey)
			var ce containerEdge
			if !use.Dot {
				ce = frameworkEdge(fw, n.Role, use)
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
			importers[fw] = append(importers[fw], keyByID[n.ID])
		}
	}
	frameworks := make([]string, 0, len(importers))
	for fw := range importers {
		frameworks = append(frameworks, fw)
	}
	sort.Strings(frameworks)
	for _, fw := range frameworks {
		by := importers[fw]
		sort.Strings(by)
		nodes = append(nodes, Node{
			ID:         NormalizeID(frameworkKey(fw)),
			Path:       fw,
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

// frameworkKey is a Go package key, such as go:go.uber.org/fx, in the form
// node imports use.
func frameworkKey(path string) string {
	return sourceindex.LangGo + ":" + path
}
