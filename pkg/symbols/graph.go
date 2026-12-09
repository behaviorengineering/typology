// Package symbols builds a portable TypeScript symbol fact graph for consumers.
package symbols

const (
	DefaultRel = "tmp/typology/package_symbols.json"

	ConfidenceExtracted = "EXTRACTED"
	ConfidenceInferred  = "INFERRED"

	KindInject       = "inject"
	KindImplements   = "implements"
	KindMemberAccess = "member_access"
)

// Graph is the symbol-level harvest document.
type Graph struct {
	Facts []Fact `json:"facts"`
}

// Fact is one symbol observation in a source file.
type Fact struct {
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line,omitempty"`
	Kind       string `json:"kind"`
	Confidence string `json:"confidence"`
	Identifier string `json:"identifier,omitempty"`
	Object     string `json:"object,omitempty"`
	Member     string `json:"member,omitempty"`
}
