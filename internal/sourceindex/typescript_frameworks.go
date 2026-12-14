package sourceindex

import (
	gts "github.com/odvcencio/gotreesitter"
)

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

// tsDecorator is the tree-sitter node type of a decorator such as
// @Injectable().
const tsDecorator = "decorator"

// nestModuleDecorator is the NestJS decorator that declares a module.
const nestModuleDecorator = "Module"

// nestWiringKeys are the @Module options that wire providers or other
// modules into the container.
var nestWiringKeys = map[string]struct{}{"providers": {}, "imports": {}}

// tsFrameworkUses returns what one package uses from each framework it
// imports, keyed by framework, merging the specifiers of one framework.
func tsFrameworkUses(uses map[string]*tsSpecUse) map[string]ImportUse {
	merged := map[string]*tsSpecUse{}
	for spec, u := range uses {
		fw, ok := tsFrameworkSpecs[spec]
		if !ok {
			continue
		}
		if merged[fw] == nil {
			merged[fw] = newTSSpecUse()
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

// hasNestModuleWiring reports a @Module decorator whose options list
// providers or imports, such as @Module({ providers: [Oven] }).
func hasNestModuleWiring(root *gts.Node, lang *gts.Language, src []byte) bool {
	found := false
	var walk func(n *gts.Node)
	walk = func(n *gts.Node) {
		if n == nil || found {
			return
		}
		if n.Type(lang) == tsDecorator && isNestModuleWiring(n, lang, src) {
			found = true
			return
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(root)
	return found
}

func isNestModuleWiring(decorator *gts.Node, lang *gts.Language, src []byte) bool {
	call := decorator.NamedChild(0)
	if call == nil || call.Type(lang) != tsCallExpression {
		return false
	}
	fn := call.ChildByFieldName("function", lang)
	if fn == nil || fn.Text(src) != nestModuleDecorator {
		return false
	}
	args := call.ChildByFieldName("arguments", lang)
	if args == nil {
		return false
	}
	options := args.NamedChild(0)
	if options == nil || options.Type(lang) != "object" {
		return false
	}
	for i := 0; i < options.NamedChildCount(); i++ {
		prop := options.NamedChild(i)
		key := prop
		if prop.Type(lang) == "pair" {
			key = prop.ChildByFieldName("key", lang)
		}
		if key == nil {
			continue
		}
		if _, ok := nestWiringKeys[key.Text(src)]; ok {
			return true
		}
	}
	return false
}
