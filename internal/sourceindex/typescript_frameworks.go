package sourceindex

import "github.com/behaviorengineering/typology/internal/meaning"

// TypeScript dependency injection frameworks that the assembly graph draws
// as one external container node each.
const (
	// FrameworkNestJS stands for @nestjs/core and @nestjs/common together.
	FrameworkNestJS    = "@nestjs"
	FrameworkInversify = "inversify"
	FrameworkTsyringe  = "tsyringe"
)

// tsFrameworkSpecs maps each import specifier of a framework to the
// framework's node.
var tsFrameworkSpecs = map[string]string{
	"@nestjs/core":     FrameworkNestJS,
	"@nestjs/common":   FrameworkNestJS,
	FrameworkInversify: FrameworkInversify,
	FrameworkTsyringe:  FrameworkTsyringe,
}

// nestModuleDecorator is the NestJS decorator that declares a module.
const nestModuleDecorator = "Module"

// nestWiringKeys are the @Module options that wire providers or other
// modules into the container.
var nestWiringKeys = map[string]struct{}{"providers": {}, "imports": {}}

// tsFrameworkUses returns what one package uses from each framework it
// imports, keyed by framework, merging the specifiers of one framework.
func tsFrameworkUses(uses map[string]*specUse) map[string]ImportUse {
	merged := map[string]*specUse{}
	for spec, u := range uses {
		fw, ok := tsFrameworkSpecs[spec]
		if !ok {
			continue
		}
		if merged[fw] == nil {
			merged[fw] = newSpecUse()
		}
		merged[fw].merge(u)
	}
	if len(merged) == 0 {
		return nil
	}
	out := make(map[string]ImportUse, len(merged))
	for fw, u := range merged {
		out[fw] = u.importUse()
	}
	return out
}

// tsDecorators returns the expressions applied to a definition, such as
// Injectable() in @Injectable().
func tsDecorators(n meaning.Node) []meaning.Node {
	switch v := n.(type) {
	case *meaning.TypeDef:
		return v.Decorators
	case *meaning.Func:
		return v.Decorators
	case *meaning.Field:
		return v.Decorators
	case *meaning.Param:
		return v.Decorators
	}
	return nil
}

// tsDecoratorCall returns the call a decorator makes and the plain name it
// calls, or nil for a decorator of another form.
func tsDecoratorCall(decorator meaning.Node) (call *meaning.Call, name string) {
	call, ok := decorator.(*meaning.Call)
	if !ok {
		return nil, ""
	}
	fn, ok := call.Callee.(*meaning.Name)
	if !ok {
		return nil, ""
	}
	return call, fn.Text
}

// hasNestModuleWiring reports a @Module decorator whose options list
// providers or imports, such as @Module({ providers: [Oven] }).
func hasNestModuleWiring(f *meaning.File) bool {
	found := false
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			for _, d := range tsDecorators(n) {
				found = found || isNestModuleWiring(d)
			}
			return !found
		})
	}
	return found
}

func isNestModuleWiring(decorator meaning.Node) bool {
	call, name := tsDecoratorCall(decorator)
	if name != nestModuleDecorator || len(call.Args) == 0 {
		return false
	}
	options, ok := call.Args[0].(*meaning.Collection)
	if !ok {
		return false
	}
	for _, item := range options.Items {
		prop, ok := item.(*meaning.Pair)
		if !ok {
			continue
		}
		if key, ok := prop.Key.(*meaning.Literal); ok {
			if _, ok := nestWiringKeys[key.Value]; ok {
				return true
			}
		}
	}
	return false
}
