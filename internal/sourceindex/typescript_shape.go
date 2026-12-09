package sourceindex

import gts "github.com/odvcencio/gotreesitter"

// TypeScriptInterfaceLooksLikeData reports exported interfaces/types that
// declare data fields, not method-only contracts.
func TypeScriptInterfaceLooksLikeData(n *gts.Node, lang *gts.Language) bool {
	if n == nil || lang == nil {
		return false
	}
	hasField := false
	var walk func(*gts.Node)
	walk = func(node *gts.Node) {
		if node == nil {
			return
		}
		switch node.Type(lang) {
		case "property_signature", "public_field_definition":
			hasField = true
			return
		}
		for i := 0; i < node.NamedChildCount(); i++ {
			walk(node.NamedChild(i))
		}
	}
	walk(n)
	return hasField
}
