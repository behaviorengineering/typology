// Package meaning holds one tree of shapes that every source language lowers
// into, so a rule can ask for a call, an import or a function without naming a
// language's own syntax nodes.
//
// Some shapes and fields are filled for one language only so far, and say so.
//
// Syntax with no shape of its own becomes a Group that keeps its parts, so a
// walk still reaches every shape nested inside it.
package meaning

// Node is one shape in the tree. The set of shapes is closed: Import, Export, Func,
// Lambda, TypeDef, ValueDef, Param, Field, Type, Call, Member, Name, Literal,
// Assign, Return, Switch, Case, Background, Channel, Pointer, Assertion,
// Collection, Pair, Index, Operation, Spread, Outer and Group.
type Node interface {
	// Source is the text the node was read from.
	Source() Span
	// Parts are the nodes directly inside this one, in source order.
	Parts() []Node
}

// Span is a stretch of source text.
type Span struct {
	// Start and End are byte offsets; End is one past the last byte.
	Start, End int
	// FirstLine and LastLine count from 1.
	FirstLine, LastLine int
}

// Source returns the span itself, which makes a type that embeds it a source node.
func (s Span) Source() Span { return s }

// Lines counts the lines the span touches.
func (s Span) Lines() int { return s.LastLine - s.FirstLine + 1 }

// File is one lowered source file, with the facts that sit beside the tree.
// Package, Generated, Clause and Comments are filled for Go only.
type File struct {
	// Package is the name the file declares for its package, if any.
	Package string
	// Generated reports a header saying that a tool wrote the file.
	Generated bool
	// Incomplete reports source the parser could not read. The rest of the tree
	// is still filled in, but shapes may be missing from it, so a rule must not
	// decide from their absence.
	Incomplete bool
	// Clause is where the file declares its package.
	Clause Span
	// Imports are all the imports in the file, wherever they are written.
	Imports []*Import
	// Decls are the top-level definitions, without the imports. A Python or
	// TypeScript file runs as it loads, so there they are all its top-level
	// statements, and an import stays where it is written.
	Decls []Node
	// Comments are the comments between definitions and inside grouped
	// definitions, in source order. Those inside a function are left out.
	Comments []*Comment
}

// Comment is a run of comments with no blank line and no code between them.
type Comment struct {
	Span
	// Texts are the single comments, with their markers.
	Texts []string
	// Trailing reports comments that follow code on their first line.
	Trailing bool
}

// Doc returns the comment written directly above s, or nil.
func (f *File) Doc(s Span) *Comment {
	for _, c := range f.Comments {
		if !c.Trailing && c.LastLine+1 == s.FirstLine {
			return c
		}
	}
	return nil
}

// Import makes another package available in the file.
type Import struct {
	Span
	Path string
	// Name is what the file calls the package. Without an alias it is guessed
	// from the path, because only the package itself declares its name. It is
	// "" when the import takes only Members.
	Name string
	// Alias reports that the file chose Name.
	Alias bool
	// Level counts the packages Path starts from: 0 for a full path, 1 for the
	// importing package, 2 for the one around it, and so on.
	Level int
	// Members are the names the file takes out of the package, as in Python's
	// from shop import cart. The name "*" takes all of them, and "default" is
	// what a TypeScript file exports without a name.
	Members []ImportMember
	// TypesOnly reports an import that is gone once the types are checked.
	TypesOnly bool
}

// ImportMember is one name taken out of a package.
type ImportMember struct {
	Name string
	// Local is what the file calls it, which is Name unless the file renames it.
	Local string
	// TypeOnly reports a name taken as a type only.
	TypeOnly bool
}

// Export makes names available to other files where the source says so, as
// TypeScript does. Go and Python decide it by the name's spelling instead.
type Export struct {
	Span
	// Decls are the definitions exported where they are written, or the value
	// of a default export.
	Decls []Node
	// Default reports the one export that other files take without a name.
	Default bool
	// Members are names of this file, each with the name others see as Local.
	Members []ImportMember
	// From is set when the names come straight from another file, or nil. Its
	// Members then hold them.
	From *Import
}

// Signature is what a function takes and returns.
type Signature struct {
	Params, Results []*Param
}

// Func is a named function or method. An interface's method has no body.
type Func struct {
	Span
	Signature
	// Name keeps its quotes when the source writes a method's name as a string.
	Name string
	// Receiver is the value a method belongs to, or nil.
	Receiver *Param
	// TypeParams are the types a generic function is written over.
	TypeParams []*Param
	// Decorators are the expressions applied to the function, outside its span.
	Decorators []Node
	// Computed is the expression that gives a method its name, or nil. Name is
	// then that expression as written.
	Computed Node
	// Abstract reports a method that a class leaves to the classes built on it.
	Abstract bool
	// Body is nil when the function is only declared.
	Body *Group
}

// Lambda is an anonymous function.
type Lambda struct {
	Span
	Signature
	// TypeParams are the types a generic function is written over.
	TypeParams []*Param
	Body       *Group
}

// TypeDef names a type: another type in Type, or a class, which has a Body.
type TypeDef struct {
	Span
	// Name is "" for a class written as a value.
	Name       string
	TypeParams []*Param
	Type       Node
	// Decorators are the expressions applied to a class, outside its span.
	Decorators []Node
	// Bases are what a class is built from, with keyword arguments as Pairs.
	Bases []Node
	// Body holds a class's statements, its methods among them, or is nil.
	Body *Group
	// Statement is the whole statement, which can define several types.
	Statement Span
}

// ValueDef declares constants or variables.
type ValueDef struct {
	Span
	Names    []string
	Constant bool
	// Type is nil when the source leaves it out.
	Type   Node
	Values []Node
	// Statement is the whole statement, which can hold several definitions.
	Statement Span
}

// Param is one parameter or result. Names sharing one written type share a Param.
type Param struct {
	Span
	Names []string
	// Type is nil when the source leaves it out. Python writes a type as an
	// expression, which can be a string, so there it is one here too.
	Type Node
	// Default is the value of a parameter the caller leaves out, or nil.
	Default Node
	// Pattern takes the argument apart, or is nil. Names is then empty.
	Pattern Node
	// Decorators are the expressions applied to the parameter.
	Decorators []Node
	// Keeps reports a constructor's parameter that is a field of the class too.
	Keeps bool
	// Rest reports a parameter that takes all remaining arguments.
	Rest bool
}

// Field is a field of a record type or of a class.
type Field struct {
	Span
	// Names is empty for an embedded field. A name written as a string keeps its
	// quotes.
	Names []string
	Type  Node
	// Tag is the text attached to the field for other tools, or nil.
	Tag *Literal
	// Value is what a class's field starts as, or nil.
	Value Node
	// Decorators are the expressions applied to a class's field.
	Decorators []Node
	// Computed is the expression that gives the field its name, or nil. Names
	// then holds that expression as written.
	Computed Node
}

// Embedded reports a field that brings in another type's members.
func (f *Field) Embedded() bool { return len(f.Names) == 0 }

// Form says how a type is written.
type Form int

// The forms a type can take.
const (
	// FormOther is any type built from others, such as a list or a map.
	FormOther Form = iota
	// FormNamed is a type mentioned by name.
	FormNamed
	// FormPointer points at the type in Inner.
	FormPointer
	// FormRecord is a set of fields.
	FormRecord
	// FormInterface is a set of methods.
	FormInterface
	// FormList is a list of any length of the type in Inner.
	FormList
	// FormMap goes from the first type in Inner to the second.
	FormMap
	// FormOf is the type of the value in Inner, as in TypeScript's typeof.
	FormOf
)

// Type is a mention of a type.
type Type struct {
	Span
	Form Form
	// Name is set for FormNamed, without its package.
	Name string
	// From is the import path of the package that holds Name, or "" when the
	// type is local, built in, or its package name matches no import.
	From string
	// Package is the package name written before Name, or nil. It is no part
	// of the type to a walk.
	Package *Name
	// BuiltIn reports a Name the language provides. It is filled for TypeScript only.
	BuiltIn bool
	// Inner holds a named type's arguments, a pointer's target, a record's
	// fields, an interface's methods, or the types another form is built from.
	Inner []Node
}

// Deref returns the type behind one pointer, or the type itself.
func (t *Type) Deref() *Type {
	if t.Form == FormPointer && len(t.Inner) == 1 {
		if target, ok := t.Inner[0].(*Type); ok {
			return target
		}
	}
	return t
}

// Call calls a function or method, or converts a value to a type: syntax alone
// cannot always tell those apart. An argument passed by name is a Pair.
type Call struct {
	Span
	Callee Node
	// TypeArgs are types written between the callee and its arguments.
	TypeArgs []Node
	Args     []Node
	// New reports a call that makes an object of the class it names.
	New bool
}

// CalleeName returns the last part of the called name, and whether it was
// reached through a value or a package. It is "" for a callee without a name.
func (c *Call) CalleeName() (name string, member bool) {
	switch fn := c.Callee.(type) {
	case *Member:
		return fn.Name, true
	case *Name:
		return fn.Text, false
	}
	return "", false
}

// Member reaches a name through a value or a package.
type Member struct {
	Span
	Of   Node
	Name string
}

// Name is a name used in an expression.
type Name struct {
	Span
	Text string
	// From is the import path the name stands for. Only a name that a Member
	// is reached through carries one. It goes by spelling: a local variable
	// named like an import is linked to that import too: Decl tells them apart.
	From string
	// Decl is the node in the same file that declares the name: a Param, an
	// Assign, a ValueDef, a TypeDef or a Func. It is nil for an import, a name
	// from another file, and a name the language provides. A Pair's key goes by
	// spelling, because only the type tells a field's name from a variable.
	// From and Decl are filled for Go only.
	Decl Node
}

// LiteralKind says what a literal value is.
type LiteralKind int

// The kinds of literal.
const (
	LiteralString LiteralKind = iota
	LiteralChar
	LiteralNumber
	LiteralBool
	LiteralNull
	// LiteralBytes is a string of raw bytes. Its Value keeps the escapes.
	LiteralBytes
)

// Literal is a value written in the source.
type Literal struct {
	Span
	Kind LiteralKind
	// Value is the text without its quotes and with its escapes resolved.
	Value string
}

// Assign puts values into targets. A form that also computes, such as +=, is
// an Operation in Python and TypeScript and a Group in Go.
//
// In Python and TypeScript there is at most one value, and each target gets all
// of it: a target that takes it apart is a Collection. In TypeScript every
// variable is declared by an Assign, and a part of a target with a default is one.
type Assign struct {
	Span
	Targets, Values []Node
	// Type is the type written beside the target, or nil.
	Type Node
	// Declares reports targets that are new variables.
	Declares bool
	// Elsewhere reports a variable that only another file or program makes, as in
	// TypeScript's declare const.
	Elsewhere bool
	// Each reports a loop that assigns every element of its one value in turn.
	Each bool
}

// Return leaves a function with values.
type Return struct {
	Span
	Values []Node
}

// Switch branches on a value, or on its type. A Python or TypeScript if statement is one too,
// where each case is its own condition.
type Switch struct {
	Span
	// Init is a statement run first, or nil.
	Init Node
	// On is the value, or nil when each case is its own condition. A branch on
	// a type has an Assertion without a type here, inside an Assign when the
	// value gets a new name.
	On    Node
	Cases []*Case
}

// Case is one branch of a Switch, or of a Channel that waits for several, or what
// a try statement does about an error.
type Case struct {
	Span
	// Values are what the branch matches, then the extra condition it sets, if
	// any; the default branch has none.
	Values []Node
	Body   []Node
}

// Background starts a call that runs beside the rest of the program.
type Background struct {
	Span
	Call Node
}

// Channel sends to, receives from, or waits on channels.
type Channel struct {
	Span
	Inner []Node
}

// Pointer takes the address of a value, or reads the value behind a pointer.
type Pointer struct {
	Span
	Of Node
	// Address reports taking the address.
	Address bool
}

// Assertion treats a value as a type it is checked to have.
type Assertion struct {
	Span
	Value Node
	// Type is nil when a Switch lists the types, and when the source only says
	// that the value is there or never changes, as in TypeScript's value!.
	Type Node
}

// Collection is a value written as its parts: a record, a list or a map. A
// TypeScript object can hold methods, and a JSX element is a Collection whose
// Type is the component it names.
type Collection struct {
	Span
	// Type is nil when the source leaves it out.
	Type  Node
	Items []Node
}

// Pair is a Collection's item with its key or field name. In TypeScript a key
// that is only a name is a Literal, and { a } is the Pair of "a" and a.
type Pair struct {
	Span
	Key, Value Node
}

// Index picks an element or a stretch of a value, or gives a generic type its
// arguments. In Go both are still Groups.
type Index struct {
	Span
	Of Node
	At []Node
}

// Operation computes a value from others. In Go it is still a Group.
type Operation struct {
	Span
	// Op is the operator as written. A chain of comparisons gives them all,
	// with a space between.
	Op       string
	Operands []Node
	// Stores reports an operator that puts its result in the first operand, as
	// += does.
	Stores bool
}

// Spread passes on or takes the parts of a value one by one, as in *args.
type Spread struct {
	Span
	Of Node
}

// Outer lists variables that a function takes from outside instead of making
// its own.
type Outer struct {
	Span
	Names []string
	// Module reports the file's own variables, not those of a function around.
	Module bool
}

// Group is syntax with no shape of its own, such as a block or an operator.
type Group struct {
	Span
	Inner []Node
	// Block reports a run of statements, such as the body of a function, a class
	// or a loop. It is filled for Python and TypeScript only.
	Block bool
	// Scope reports that names declared inside end with the group.
	Scope bool
}

// Parts returns nothing: an import holds no other shape.
func (*Import) Parts() []Node { return nil }

// Parts returns what is defined or given, and the import the names come from.
func (e *Export) Parts() []Node {
	if e.From == nil {
		return e.Decls
	}
	return append(append([]Node(nil), e.Decls...), e.From)
}

// Parts returns the decorators, computed name, receiver, type parameters,
// parameters, results and body.
func (f *Func) Parts() []Node {
	out := appendNode(append([]Node(nil), f.Decorators...), f.Computed)
	if f.Receiver != nil {
		out = append(out, f.Receiver)
	}
	out = appendParams(out, f.TypeParams)
	return appendBody(f.appendTo(out), f.Body)
}

// Parts returns the type parameters, parameters, results and body.
func (l *Lambda) Parts() []Node {
	return appendBody(l.appendTo(appendParams(nil, l.TypeParams)), l.Body)
}

// Parts returns the decorators, type parameters, bases, type and body.
func (t *TypeDef) Parts() []Node {
	out := appendParams(append([]Node(nil), t.Decorators...), t.TypeParams)
	return appendBody(appendNode(append(out, t.Bases...), t.Type), t.Body)
}

// Parts returns the type and the values.
func (v *ValueDef) Parts() []Node { return append(appendNode(nil, v.Type), v.Values...) }

// Parts returns the decorators, pattern, type and default.
func (p *Param) Parts() []Node {
	out := appendNode(append([]Node(nil), p.Decorators...), p.Pattern)
	return appendNode(appendNode(out, p.Type), p.Default)
}

// Parts returns the decorators, computed name, type, tag and value.
func (f *Field) Parts() []Node {
	out := appendNode(append([]Node(nil), f.Decorators...), f.Computed)
	out = appendNode(out, f.Type)
	if f.Tag != nil {
		out = append(out, f.Tag)
	}
	return appendNode(out, f.Value)
}

// Parts returns the types, fields or methods inside.
func (t *Type) Parts() []Node { return t.Inner }

// Parts returns the callee, type arguments and arguments.
func (c *Call) Parts() []Node {
	return append(append(appendNode(nil, c.Callee), c.TypeArgs...), c.Args...)
}

// Parts returns what the name is reached through.
func (m *Member) Parts() []Node { return appendNode(nil, m.Of) }

// Parts returns nothing: a name holds no other shape.
func (*Name) Parts() []Node { return nil }

// Parts returns nothing: a literal holds no other shape.
func (*Literal) Parts() []Node { return nil }

// Parts returns the targets, the type and the values.
func (a *Assign) Parts() []Node {
	return append(appendNode(joinNodes(a.Targets, nil), a.Type), a.Values...)
}

// Parts returns the values.
func (r *Return) Parts() []Node { return r.Values }

// Parts returns the first statement, the value and the cases.
func (s *Switch) Parts() []Node {
	out := appendNode(appendNode(nil, s.Init), s.On)
	for _, c := range s.Cases {
		out = append(out, c)
	}
	return out
}

// Parts returns the values and the body.
func (c *Case) Parts() []Node { return joinNodes(c.Values, c.Body) }

// Parts returns the call.
func (b *Background) Parts() []Node { return appendNode(nil, b.Call) }

// Parts returns the channels, values and cases.
func (c *Channel) Parts() []Node { return c.Inner }

// Parts returns the value or the pointer.
func (p *Pointer) Parts() []Node { return appendNode(nil, p.Of) }

// Parts returns the value and the type.
func (a *Assertion) Parts() []Node { return appendNode(appendNode(nil, a.Value), a.Type) }

// Parts returns the type and the items.
func (c *Collection) Parts() []Node { return append(appendNode(nil, c.Type), c.Items...) }

// Parts returns the key and the value.
func (p *Pair) Parts() []Node { return appendNode(appendNode(nil, p.Key), p.Value) }

// Parts returns the value and what picks from it.
func (i *Index) Parts() []Node { return append(appendNode(nil, i.Of), i.At...) }

// Parts returns the operands.
func (o *Operation) Parts() []Node { return o.Operands }

// Parts returns the value.
func (s *Spread) Parts() []Node { return appendNode(nil, s.Of) }

// Parts returns nothing: the names hold no other shape.
func (*Outer) Parts() []Node { return nil }

// Parts returns the shapes inside.
func (g *Group) Parts() []Node { return g.Inner }

// joinNodes returns a new list, so neither shape's own list can be changed.
func joinNodes(a, b []Node) []Node {
	return append(append(make([]Node, 0, len(a)+len(b)), a...), b...)
}

func (s Signature) appendTo(out []Node) []Node {
	return appendParams(appendParams(out, s.Params), s.Results)
}

func appendParams(out []Node, params []*Param) []Node {
	for _, p := range params {
		out = append(out, p)
	}
	return out
}

// appendBody keeps a nil *Group from becoming a non-nil Node.
func appendBody(out []Node, body *Group) []Node {
	if body == nil {
		return out
	}
	return append(out, body)
}

func appendNode(out []Node, n Node) []Node {
	if n == nil {
		return out
	}
	return append(out, n)
}

// Walk visits n and everything inside it, parents first. It skips the parts of
// a node when visit returns false.
func Walk(n Node, visit func(Node) bool) {
	if n == nil || !visit(n) {
		return
	}
	for _, part := range n.Parts() {
		Walk(part, visit)
	}
}
