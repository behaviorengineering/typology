package sourceindex

import (
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// pyTypeAliasAnnotation marks an explicit type alias, X: TypeAlias = ...
const pyTypeAliasAnnotation = "TypeAlias"

// pyTypeAliasGenerics are the typing names whose subscript, assigned at
// module level, makes a type alias: the typing generics plus Literal and
// Union.
var pyTypeAliasGenerics = func() map[string]struct{} {
	out := map[string]struct{}{"Literal": {}, "Union": {}}
	for name := range pyTypingGenerics {
		out[name] = struct{}{}
	}
	return out
}()

// pyTypeFactories are the calls that make a type, such as
// UserId = NewType("UserId", int).
var pyTypeFactories = map[string]struct{}{
	"NewType": {}, "TypeVar": {}, "ParamSpec": {}, "TypeVarTuple": {},
	"NamedTuple": {}, "namedtuple": {}, "TypedDict": {},
}

// isPyTypeAliasValue reports a module-level value that names a type: a
// generic such as Callable[[Settings], Factory] or Literal["a", "b"], a
// union such as Chunk | Website, or a type factory such as NewType.
func isPyTypeAliasValue(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Index:
		return hasName(pyTypeAliasGenerics, pyLastName(v.Of))
	case *meaning.Operation:
		return v.Op == pyUnion && len(v.Operands) == 2 && isPyUnionMember(v.Operands[0]) && isPyUnionMember(v.Operands[1])
	case *meaning.Call:
		return hasName(pyTypeFactories, pyLastName(v.Callee))
	}
	return false
}

// pyUnion is the operator between the types of a union.
const pyUnion = "|"

// isPyUnionMember reports one side of a union type: a class-like name, None,
// a generic, or another union.
func isPyUnionMember(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Name, *meaning.Member:
		return pyLooksLikeClassName(pyLastName(v))
	case *meaning.Literal:
		return v.Kind == meaning.LiteralNull
	}
	return isPyTypeAliasValue(n)
}

// pyLooksLikeClassName reports a CapWords name such as Chunk, which a
// constant such as MAX_SIZE is not.
func pyLooksLikeClassName(name string) bool {
	return pyLooksLikeClass(name) && strings.ToUpper(name) != name
}
