package sourceindex

import (
	"strings"

	"github.com/tamnd/gopapy/v2/parser2"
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
func isPyTypeAliasValue(e parser2.Expr) bool {
	switch v := e.(type) {
	case *parser2.Subscript:
		return hasName(pyTypeAliasGenerics, pyLastName(v.Value))
	case *parser2.BinOp:
		return isPyUnionMember(v.Left) && isPyUnionMember(v.Right)
	case *parser2.Call:
		return hasName(pyTypeFactories, pyLastName(v.Func))
	}
	return false
}

// isPyUnionMember reports one side of a union type: a class-like name, None,
// a generic, or another union.
func isPyUnionMember(e parser2.Expr) bool {
	switch v := e.(type) {
	case *parser2.Name, *parser2.Attribute:
		return pyLooksLikeClassName(pyLastName(v))
	case *parser2.Constant:
		return v.Value == nil
	}
	return isPyTypeAliasValue(e)
}

// pyLooksLikeClassName reports a CapWords name such as Chunk, which a
// constant such as MAX_SIZE is not.
func pyLooksLikeClassName(name string) bool {
	return pyLooksLikeClass(name) && strings.ToUpper(name) != name
}
