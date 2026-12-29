package sourceindex

import "github.com/behaviorengineering/typology/internal/meaning"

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

func appendSymbolFact(pkgPath, relFile string, fact TSSymbolFact) {
	if symbolFactsByPkg == nil {
		symbolFactsByPkg = map[string][]TSSymbolFact{}
	}
	fact.Package = pkgPath
	fact.File = relFile
	symbolFactsByPkg[pkgPath] = append(symbolFactsByPkg[pkgPath], fact)
}

// collectTSSymbols records the injected tokens, the types classes are built
// from and the members read in one file.
func collectTSSymbols(f *meaning.File, pkgPath, relFile string) {
	add := func(n meaning.Node, fact TSSymbolFact) {
		fact.Line = n.Source().FirstLine
		appendSymbolFact(pkgPath, relFile, fact)
	}
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			for _, d := range tsDecorators(n) {
				addTSInject(d, add)
			}
			switch v := n.(type) {
			case *meaning.TypeDef:
				// A class written as a value has no name and is left out.
				if v.Body != nil && v.Name != "" {
					for _, base := range v.Bases {
						addTSBase(base, add)
					}
				}
			case *meaning.Member:
				addTSMemberAccess(v, add)
			}
			return true
		})
	}
}

func addTSInject(decorator meaning.Node, add func(meaning.Node, TSSymbolFact)) {
	call, name := tsDecoratorCall(decorator)
	// InversifyJS spells the decorator inject; NestJS spells it Inject.
	if (name != "inject" && name != "Inject") || len(call.Args) == 0 {
		return
	}
	fact := TSSymbolFact{Kind: SymbolKindInject, Confidence: SymbolConfidenceInferred}
	if token, ok := call.Args[0].(*meaning.Name); ok && !isTSKeywordName(token) {
		fact.Confidence, fact.Identifier = SymbolConfidenceExtracted, token.Text
	}
	add(call, fact)
}

// addTSBase records the names in what a class extends or implements, without
// the type arguments of an implemented type.
func addTSBase(base meaning.Node, add func(meaning.Node, TSSymbolFact)) {
	meaning.Walk(base, func(n meaning.Node) bool {
		name := ""
		switch v := n.(type) {
		case *meaning.Name:
			name = v.Text
		case *meaning.Type:
			if v.Form != meaning.FormNamed || v.BuiltIn {
				return true
			}
			name = v.Name
			if v.Package != nil {
				name = v.Package.Text + "." + name
			}
		default:
			return true
		}
		add(n, TSSymbolFact{Kind: SymbolKindImplements, Confidence: SymbolConfidenceExtracted, Identifier: name})
		return false
	})
}

func addTSMemberAccess(m *meaning.Member, add func(meaning.Node, TSSymbolFact)) {
	if m.Name == "" {
		return
	}
	fact := TSSymbolFact{Kind: SymbolKindMemberAccess, Confidence: SymbolConfidenceInferred, Member: m.Name}
	if of, ok := m.Of.(*meaning.Name); ok && !isTSKeywordName(of) {
		fact.Confidence, fact.Object = SymbolConfidenceExtracted, of.Text
	}
	add(m, fact)
}

// isTSKeywordName reports a name the language gives, such as this, which says
// nothing about where a member comes from.
func isTSKeywordName(n *meaning.Name) bool { return n.Text == tsThisName || n.Text == "super" }
