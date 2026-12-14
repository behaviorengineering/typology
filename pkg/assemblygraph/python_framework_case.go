package assemblygraph

import (
	"sort"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// Names that several frameworks' tables share, across Go, Python and
// TypeScript.
const (
	memberBind     = "bind"
	memberResolve  = "resolve"
	nameInject     = "inject"
	nameInjectType = "Inject"
	nameInjectable = "Injectable"
	nameProvide    = "Provide"
)

// pyFrameworkContainers are the classes whose construction creates each
// framework's container, such as Injector() or punq.Container().
var pyFrameworkContainers = map[string]map[string]struct{}{
	sourceindex.FrameworkInjector: {"Injector": {}},
	sourceindex.FrameworkPunq:     {pyContainerClass: {}},
	sourceindex.FrameworkLagom:    {pyContainerClass: {}, "ExplicitContainer": {}, "ContextContainer": {}},
}

// pyContainerClass is the container class of punq and lagom.
const pyContainerClass = "Container"

// pyFrameworkWiring are, per framework, the names that declare what the
// container provides, which make an importer a root: an injector Module or
// @provider, a lagom @dependency_definition, or a dependency-injector
// container class or provider.
var pyFrameworkWiring = map[string]map[string]struct{}{
	sourceindex.FrameworkInjector: {"Module": {}, "provider": {}, "multiprovider": {}},
	sourceindex.FrameworkLagom:    {"dependency_definition": {}, "context_dependency_definition": {}},
	sourceindex.FrameworkDependencyInjector: {
		"DeclarativeContainer": {}, "DynamicContainer": {}, "Singleton": {}, "Factory": {},
		"Configuration": {}, "Resource": {}, "Callable": {}, "Coroutine": {}, "Object": {},
		"Dependency": {}, "DependenciesContainer": {}, "ThreadSafeSingleton": {},
		"ThreadLocalSingleton": {}, "Selector": {}, "Aggregate": {},
	},
}

// pyRegistrationMembers are the container members that register a service:
// injector's binder.bind, punq's register, lagom's define and
// container[Db] = db, besides any member that starts with register.
var pyRegistrationMembers = map[string]struct{}{
	memberBind: {}, "multibind": {}, "install": {}, "define": {}, "__setitem__": {},
}

// pyLookupMembers are the container members that look a service up, such as
// injector.get, punq's resolve and lagom's container[Db].
var pyLookupMembers = map[string]map[string]struct{}{
	sourceindex.FrameworkInjector: {"get": {}, "create_object": {}, "call_with_injection": {}},
	sourceindex.FrameworkPunq:     {memberResolve: {}, "resolve_all": {}, "instantiate": {}},
	sourceindex.FrameworkLagom:    {memberResolve: {}, "partial": {}, "magic_partial": {}, "__getitem__": {}},
}

// pyInjectionNames are, per framework, the decorators and markers that
// declare what a function or class needs, which make an importer a
// parameter: the framework supplies the values.
var pyInjectionNames = map[string]map[string]struct{}{
	sourceindex.FrameworkInjector: {
		nameInject: {}, "singleton": {}, "threadlocal": {}, "noscope": {}, "noninjectable": {},
		nameInjectType: {}, "NoInject": {}, "ProviderOf": {}, "AssistedBuilder": {}, "ClassAssistedBuilder": {},
	},
	sourceindex.FrameworkLagom: {
		"injectable": {}, nameInjectable: {}, "bind_to_container": {}, "magic_bind_to_container": {},
	},
	sourceindex.FrameworkDependencyInjector: {nameProvide: {}, "Provider": {}, "Closing": {}, nameInject: {}},
	sourceindex.FrameworkFastAPI:            {fastAPIDepends: {}, "Security": {}},
}

// fastAPIDepends is FastAPI's marker for a route parameter the framework
// supplies.
const fastAPIDepends = "Depends"

// flaskCurrentApp is Flask's proxy to the running application, whose
// extensions hold the shared services.
const flaskCurrentApp = "current_app"

// drawsPyFrameworkEdge reports whether an import of a Python framework gets
// an edge. FastAPI and Flask are web frameworks first, so only Depends or
// Security, and Flask's current_app, touch a container. FastAPI() and
// Flask's g don't.
func drawsPyFrameworkEdge(framework string, use sourceindex.ImportUse) bool {
	switch framework {
	case sourceindex.FrameworkFastAPI:
		return usesAnyName(use, pyInjectionNames[framework])
	case sourceindex.FrameworkFlask:
		return usesAnyName(use, map[string]struct{}{flaskCurrentApp: {}})
	}
	return true
}

// judgePyFrameworkUse gives an edge into a Python framework node its case,
// as decision point 05 sets out. Creating the container, such as
// Injector() or punq.Container(), declaring what it provides, such as an
// injector Module or a dependency-injector provider, or registering into
// it, such as binder.bind or container.register, makes it a root. A root
// stays a root when it also looks services up. Otherwise a lookup such as
// injector.get(Db) or container.resolve(Db), or a read of Flask's
// current_app, makes it a locator. Otherwise an injection marker such as
// @inject, Provide or Depends, or a type use, makes it a parameter. Flask
// has no container to create or fill, so a Flask edge, drawn only for
// current_app, is always a locator.
func judgePyFrameworkUse(framework string, use sourceindex.ImportUse) containerJudgement {
	if framework == sourceindex.FrameworkFlask {
		return containerJudgement{Case: CaseLocator, Accessors: pyFrameworkLookups(framework, use)}
	}
	if pyFrameworkRoot(framework, use) {
		return containerJudgement{Case: CaseRoot}
	}
	if lookups := pyFrameworkLookups(framework, use); len(lookups) > 0 {
		return containerJudgement{Case: CaseLocator, Accessors: lookups}
	}
	if usesAnyName(use, pyInjectionNames[framework]) || len(use.Types) > 0 {
		return containerJudgement{Case: CaseParameter}
	}
	return containerJudgement{}
}

func pyFrameworkRoot(framework string, use sourceindex.ImportUse) bool {
	types := nameSet(use.Types)
	for _, name := range use.Names {
		if hasName(pyFrameworkContainers[framework], name) && !hasName(types, name) {
			return true
		}
	}
	if usesAnyName(use, pyFrameworkWiring[framework]) {
		return true
	}
	for _, members := range use.Fields {
		for _, m := range members {
			if isSingletonRegistration(m) || hasName(pyRegistrationMembers, m) {
				return true
			}
		}
	}
	return false
}

// pyFrameworkLookups returns the lookups an importer makes, such as
// Injector.get, sorted.
func pyFrameworkLookups(framework string, use sourceindex.ImportUse) []string {
	var out []string
	if framework == sourceindex.FrameworkFlask {
		members := use.Fields[flaskCurrentApp]
		if len(members) == 0 {
			return []string{flaskCurrentApp}
		}
		for _, m := range members {
			out = append(out, flaskCurrentApp+"."+m)
		}
		return out
	}
	lookups := pyLookupMembers[framework]
	for name, members := range use.Fields {
		for _, m := range members {
			if hasName(lookups, m) {
				out = append(out, name+"."+m)
			}
		}
	}
	sort.Strings(out)
	return out
}

// usesAnyName reports an importer that uses one of names, as an imported
// name such as inject, or as a member of an imported module such as
// providers.Singleton.
func usesAnyName(use sourceindex.ImportUse, names map[string]struct{}) bool {
	for _, name := range use.Names {
		if hasName(names, name) {
			return true
		}
		for _, m := range use.Fields[name] {
			if hasName(names, m) {
				return true
			}
		}
	}
	return false
}
