package sourceindex

import (
	"strings"

	"github.com/tamnd/gopapy/v2/parser2"
)

// Python dependency injection frameworks and framework globals that the
// assembly graph draws as one external container node each, keyed by the
// top-level module a file imports.
const (
	FrameworkDependencyInjector = "dependency_injector"
	FrameworkInjector           = "injector"
	FrameworkPunq               = "punq"
	FrameworkLagom              = "lagom"
	FrameworkFastAPI            = "fastapi"
	FrameworkFlask              = "flask"
)

// pyFrameworks are the top-level modules of the Python frameworks.
var pyFrameworks = map[string]struct{}{
	FrameworkDependencyInjector: {}, FrameworkInjector: {}, FrameworkPunq: {},
	FrameworkLagom: {}, FrameworkFastAPI: {}, FrameworkFlask: {},
}

// pyDIContainerBases are the dependency-injector classes a container class
// subclasses.
var pyDIContainerBases = map[string]struct{}{"DeclarativeContainer": {}, "DynamicContainer": {}}

// pyDIMarkers are the dependency-injector markers that name a provider for
// the framework to inject, such as Provide[Container.db].
var pyDIMarkers = map[string]struct{}{"Provide": {}, "Provider": {}, "Closing": {}}

// pyFrameworkUses returns what one package uses from each framework it
// imports, keyed by framework, in the form ImportUses has for a first-party
// package: the names a from import brings in, and the attributes read on a
// plain import. A framework whose top-level module is also a scanned
// package, such as flask in Flask's own repo, is first-party and left out.
func pyFrameworkUses(raw map[pyImportKey]*pyRawUse, firstParty map[string]string) map[string]ImportUse {
	merged := map[string]*specUse{}
	for key, u := range raw {
		if key.level > 0 {
			continue
		}
		top, _, _ := strings.Cut(strings.TrimSpace(key.module), ".")
		if _, ok := pyFrameworks[top]; !ok {
			continue
		}
		if _, scanned := firstParty[top]; scanned {
			continue
		}
		su := merged[top]
		if su == nil {
			su = newSpecUse()
			merged[top] = su
		}
		if key.name != "" {
			addPyEntity(su, key.name, &u.self, u.typeOnly)
			continue
		}
		for attr, e := range u.attrs {
			addPyEntity(su, attr, e, u.typeOnly)
		}
	}
	if len(merged) == 0 {
		return nil
	}
	out := make(map[string]ImportUse, len(merged))
	for fw, su := range merged {
		out[fw] = su.importUse()
	}
	return out
}

// collectPythonContainerClasses adds to out the public module-level classes
// of one file that subclass a dependency-injector container, such as
// `class Container(containers.DeclarativeContainer):`.
func collectPythonContainerClasses(body []parser2.Stmt, out map[string]struct{}) {
	for _, st := range body {
		switch n := st.(type) {
		case *parser2.ClassDef:
			if !isPublicPythonName(n.Name) {
				continue
			}
			for _, base := range n.Bases {
				if hasName(pyDIContainerBases, pyLastName(base)) {
					out[n.Name] = struct{}{}
				}
			}
		case *parser2.If:
			collectPythonContainerClasses(n.Body, out)
			collectPythonContainerClasses(n.Orelse, out)
		default:
			for _, b := range nestedPythonBodies(st) {
				collectPythonContainerClasses(b, out)
			}
		}
	}
}

// pyLastName returns the last name of a name or attribute chain, such as
// DeclarativeContainer in containers.DeclarativeContainer, or "".
func pyLastName(e parser2.Expr) string {
	switch n := e.(type) {
	case *parser2.Name:
		return n.Id
	case *parser2.Attribute:
		return n.Attr
	}
	return ""
}

func hasName(set map[string]struct{}, name string) bool {
	_, ok := set[name]
	return ok
}
