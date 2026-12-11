package sourceindex

import (
	"bytes"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
)

const (
	SymbolConfidenceExtracted = "EXTRACTED"
	SymbolConfidenceInferred  = "INFERRED"
)

const (
	SymbolKindInject       = "inject"
	SymbolKindImplements   = "implements"
	SymbolKindMemberAccess = "member_access"
)

// TSSymbolFact is one symbol-level observation from a TypeScript source file.
type TSSymbolFact struct {
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line,omitempty"`
	Kind       string `json:"kind"`
	Confidence string `json:"confidence"`
	// Identifier names an injected token or implemented type.
	Identifier string `json:"identifier,omitempty"`
	Object     string `json:"object,omitempty"`
	Member     string `json:"member,omitempty"`
}

// CollectTypeScriptSymbolFacts scans TypeScript packages and returns symbol facts.
func CollectTypeScriptSymbolFacts(repoRoot string) ([]TSSymbolFact, error) {
	symbolFactsByPkg = map[string][]TSSymbolFact{}
	defer func() { symbolFactsByPkg = nil }()
	_, _, err := BuildTypeScript(repoRoot)
	if err != nil {
		return nil, err
	}
	var out []TSSymbolFact
	for _, facts := range symbolFactsByPkg {
		out = append(out, facts...)
	}
	return out, nil
}

var symbolFactsByPkg map[string][]TSSymbolFact

func tsLineOf(src []byte, n *gts.Node) int {
	if n == nil {
		return 0
	}
	start := int(n.StartByte())
	if start <= 0 {
		return 1
	}
	if start > len(src) {
		start = len(src)
	}
	return 1 + bytes.Count(src[:start], []byte{'\n'})
}

func appendSymbolFact(pkgPath, relFile string, fact TSSymbolFact) {
	if symbolFactsByPkg == nil {
		symbolFactsByPkg = map[string][]TSSymbolFact{}
	}
	fact.Package = pkgPath
	fact.File = relFile
	symbolFactsByPkg[pkgPath] = append(symbolFactsByPkg[pkgPath], fact)
}

func collectTSInjectDecorator(n *gts.Node, lang *gts.Language, src []byte, pkgPath, relFile string) {
	if n == nil || n.Type(lang) != "decorator" {
		return
	}
	var call *gts.Node
	for i := 0; i < n.NamedChildCount(); i++ {
		child := n.NamedChild(i)
		if child != nil && child.Type(lang) == "call_expression" {
			call = child
			break
		}
	}
	if call == nil {
		return
	}
	fn := call.ChildByFieldName("function", lang)
	// InversifyJS spells the decorator inject; NestJS spells it Inject.
	if fn == nil || fn.Type(lang) != tsIdentifierNode || (fn.Text(src) != "inject" && fn.Text(src) != "Inject") {
		return
	}
	args := call.ChildByFieldName("arguments", lang)
	if args == nil || args.NamedChildCount() == 0 {
		return
	}
	arg := args.NamedChild(0)
	conf := SymbolConfidenceInferred
	id := ""
	if arg != nil && arg.Type(lang) == tsIdentifierNode {
		conf = SymbolConfidenceExtracted
		id = strings.TrimSpace(arg.Text(src))
	}
	appendSymbolFact(pkgPath, relFile, TSSymbolFact{
		Line:       tsLineOf(src, n),
		Kind:       SymbolKindInject,
		Confidence: conf,
		Identifier: id,
	})
}

func collectTSImplements(n *gts.Node, lang *gts.Language, src []byte, pkgPath, relFile string) {
	if n == nil {
		return
	}
	switch n.Type(lang) {
	case "implements_clause", "class_heritage":
		for i := 0; i < n.NamedChildCount(); i++ {
			collectTSImplementsType(n.NamedChild(i), lang, src, pkgPath, relFile)
		}
	default:
		for i := 0; i < n.NamedChildCount(); i++ {
			collectTSImplements(n.NamedChild(i), lang, src, pkgPath, relFile)
		}
	}
}

func collectTSImplementsType(n *gts.Node, lang *gts.Language, src []byte, pkgPath, relFile string) {
	if n == nil {
		return
	}
	switch n.Type(lang) {
	case "type_identifier", tsIdentifierNode, "nested_type_identifier":
		name := strings.TrimSpace(n.Text(src))
		if name != "" {
			appendSymbolFact(pkgPath, relFile, TSSymbolFact{
				Line:       tsLineOf(src, n),
				Kind:       SymbolKindImplements,
				Confidence: SymbolConfidenceExtracted,
				Identifier: name,
			})
		}
	case "generic_type":
		if name := n.ChildByFieldName("name", lang); name != nil {
			collectTSImplementsType(name, lang, src, pkgPath, relFile)
		}
	default:
		for i := 0; i < n.NamedChildCount(); i++ {
			collectTSImplementsType(n.NamedChild(i), lang, src, pkgPath, relFile)
		}
	}
}

func collectTSMemberAccess(n *gts.Node, lang *gts.Language, src []byte, pkgPath, relFile string) {
	if n == nil {
		return
	}
	typ := n.Type(lang)
	switch typ {
	case "member_expression", "optional_member_expression":
		obj := n.ChildByFieldName("object", lang)
		prop := n.ChildByFieldName("property", lang)
		if obj == nil || prop == nil {
			return
		}
		objName := ""
		conf := SymbolConfidenceInferred
		if obj.Type(lang) == tsIdentifierNode {
			objName = strings.TrimSpace(obj.Text(src))
			conf = SymbolConfidenceExtracted
		}
		member := strings.TrimSpace(prop.Text(src))
		if member == "" {
			return
		}
		appendSymbolFact(pkgPath, relFile, TSSymbolFact{
			Line:       tsLineOf(src, n),
			Kind:       SymbolKindMemberAccess,
			Confidence: conf,
			Object:     objName,
			Member:     member,
		})
	}
}

func walkTSNodeSymbols(
	n *gts.Node,
	lang *gts.Language,
	src []byte,
	pkgPath, relFile string,
) {
	if n == nil {
		return
	}
	typ := n.Type(lang)
	switch typ {
	case "decorator":
		collectTSInjectDecorator(n, lang, src, pkgPath, relFile)
	case "class_declaration", "abstract_class_declaration":
		for i := 0; i < n.NamedChildCount(); i++ {
			child := n.NamedChild(i)
			if child != nil && (child.Type(lang) == "implements_clause" || child.Type(lang) == "class_heritage") {
				collectTSImplements(child, lang, src, pkgPath, relFile)
			}
		}
	case "member_expression", "optional_member_expression":
		collectTSMemberAccess(n, lang, src, pkgPath, relFile)
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		walkTSNodeSymbols(n.NamedChild(i), lang, src, pkgPath, relFile)
	}
}
