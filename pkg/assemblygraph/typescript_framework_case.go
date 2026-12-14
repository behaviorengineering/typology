package assemblygraph

import (
	"sort"
	"strings"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// nestContainerNames are the NestJS names that touch the container. An
// import that uses none of them, such as one for routes, pipes or
// exceptions, gets no edge into the NestJS node.
var nestContainerNames = map[string]struct{}{
	nestModule: {}, nameInjectable: {}, nameInjectType: {}, "Optional": {}, "NestFactory": {}, "ModuleRef": {},
	"INestApplication": {}, "INestApplicationContext": {},
}

// nestModule is the NestJS decorator that declares a module.
const nestModule = "Module"

// nestFactory creates a NestJS application, and with it the container.
const nestFactory = "NestFactory"

// nestCreatePrefix starts the NestFactory methods that create an
// application: create, createApplicationContext and createMicroservice.
const nestCreatePrefix = "create"

// tsLookupMembers are the container members that look a service up.
var tsLookupMembers = map[string]struct{}{
	"get": {}, "getAll": {}, "getNamed": {}, "getTagged": {}, "getAsync": {},
	memberResolve: {}, "resolveAll": {},
}

// tsFrameworkWiringMembers register services into an InversifyJS or
// tsyringe container, besides any member that starts with register.
var tsFrameworkWiringMembers = map[string]struct{}{memberBind: {}, "rebind": {}, "load": {}, "loadAsync": {}}

// inversifyWiringValues are the InversifyJS classes whose construction
// builds or fills a container.
var inversifyWiringValues = map[string]struct{}{"Container": {}, "ContainerModule": {}, "AsyncContainerModule": {}}

// tsInjectionNames are the decorators and helpers a class uses to declare
// what it needs, which make an importer a parameter.
var tsInjectionNames = map[string]struct{}{
	nameInjectable: {}, nameInjectType: {}, "Optional": {},
	"injectable": {}, nameInject: {}, "multiInject": {}, "optional": {}, "named": {}, "tagged": {},
	"singleton": {}, "autoInjectable": {}, "injectAll": {}, "scoped": {}, "registry": {},
}

// drawsTSFrameworkEdge reports whether an import of a TypeScript framework
// gets an edge. A NestJS import does only when it uses a container name.
func drawsTSFrameworkEdge(framework string, use sourceindex.ImportUse) bool {
	if framework != sourceindex.FrameworkNestJS {
		return true
	}
	for _, name := range use.Names {
		if hasName(nestContainerNames, name) {
			return true
		}
	}
	return false
}

// judgeTSFrameworkUse gives an edge into a TypeScript framework node its
// case, as decision point 06 sets out. Creating or filling the container
// makes it a root: NestFactory.create, a @Module with providers or imports,
// new Container(), or a registration such as bind or register. A root stays
// a root when it also looks services up. Otherwise a lookup such as
// moduleRef.get, app.get or container.resolve makes it a locator. Otherwise
// an injection decorator such as @Injectable() or @inject(token), or a
// type use, makes it a parameter.
func judgeTSFrameworkUse(framework string, use sourceindex.ImportUse, nestModuleWiring bool) containerJudgement {
	if tsFrameworkRoot(framework, use, nestModuleWiring) {
		return containerJudgement{Case: CaseRoot}
	}
	var lookups []string
	for name, members := range use.Fields {
		for _, m := range members {
			if hasName(tsLookupMembers, m) {
				lookups = append(lookups, name+"."+m)
			}
		}
	}
	if len(lookups) > 0 {
		sort.Strings(lookups)
		return containerJudgement{Case: CaseLocator, Accessors: lookups}
	}
	for _, name := range use.Names {
		if hasName(tsInjectionNames, name) {
			return containerJudgement{Case: CaseParameter}
		}
	}
	if len(use.Types) > 0 {
		return containerJudgement{Case: CaseParameter}
	}
	return containerJudgement{}
}

func tsFrameworkRoot(framework string, use sourceindex.ImportUse, nestModuleWiring bool) bool {
	types := nameSet(use.Types)
	switch framework {
	case sourceindex.FrameworkNestJS:
		for _, m := range use.Fields[nestFactory] {
			if strings.HasPrefix(m, nestCreatePrefix) {
				return true
			}
		}
		return nestModuleWiring && hasName(nameSet(use.Names), nestModule)
	case sourceindex.FrameworkInversify:
		for _, name := range use.Names {
			if hasName(inversifyWiringValues, name) && !hasName(types, name) {
				return true
			}
		}
	}
	for _, members := range use.Fields {
		for _, m := range members {
			if strings.HasPrefix(m, registerPrefix) || hasName(tsFrameworkWiringMembers, m) {
				return true
			}
		}
	}
	return false
}
