// Package meaning holds one tree of shapes that every source language lowers
// into, so a rule can ask for a call, an import or a function without naming a
// language's own syntax nodes.
//
// Syntax with no shape of its own becomes a Group that keeps its parts, so a
// walk still reaches every shape nested inside it.
package meaning

// Node is one shape in the tree. The set of shapes is closed: Import, Func,
// Lambda, TypeDef, ValueDef, Param, Field, Type, Call, Member, Name, Literal,
// Assign, Return, Switch, Case, Background, Channel, Pointer, Assertion,
// Collection, Pair and Group.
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
type File struct {
	// Package is the name the file declares for its package, if any.
	Package string
	// Generated reports a header saying that a tool wrote the file.
	Generated bool
	// Incomplete reports source the parser could not read, which now and then
	// is valid code. The rest of the tree is still filled in, but shapes may be
	// missing from it, so a rule must not decide from their absence.
	Incomplete bool
	// Clause is where the file declares its package.
	Clause  Span
	Imports []*Import
	// Decls are the top-level definitions, without the imports.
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
	// from the path, because only the package itself declares its name.
	Name string
	// Alias reports that the file chose Name.
	Alias bool
}

// Signature is what a function takes and returns.
type Signature struct {
	Params, Results []*Param
}

// Func is a named function or method. An interface's method has no body.
type Func struct {
	Span
	Signature
	Name string
	// Receiver is the value a method belongs to, or nil.
	Receiver *Param
	// TypeParams are the types a generic function is written over.
	TypeParams []*Param
	// Body is nil when the function is only declared.
	Body *Group
}

// Lambda is an anonymous function.
type Lambda struct {
	Span
	Signature
	Body *Group
}

// TypeDef names a type.
type TypeDef struct {
	Span
	Name       string
	TypeParams []*Param
	Type       Node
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
	Type  Node
	// Rest reports a parameter that takes all remaining arguments.
	Rest bool
}

// Field is a field of a record type.
type Field struct {
	Span
	// Names is empty for an embedded field.
	Names []string
	Type  Node
	// Tag is the text attached to the field for other tools, or nil.
	Tag *Literal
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
// cannot always tell those apart.
type Call struct {
	Span
	Callee Node
	// TypeArgs are types written between the callee and its arguments.
	TypeArgs []Node
	Args     []Node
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
)

// Literal is a value written in the source.
type Literal struct {
	Span
	Kind LiteralKind
	// Value is the text without its quotes and with its escapes resolved.
	Value string
}

// Assign puts values into targets. A form that also computes, such as +=, is a Group.
type Assign struct {
	Span
	Targets, Values []Node
	// Declares reports targets that are new variables.
	Declares bool
	// Each reports a loop that assigns every element of its one value in turn.
	Each bool
}

// Return leaves a function with values.
type Return struct {
	Span
	Values []Node
}

// Switch branches on a value, or on its type.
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

// Case is one branch of a Switch, or of a Channel that waits for several.
type Case struct {
	Span
	// Values are what the branch matches; the default branch has none.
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
	// Type is nil when a Switch lists the types.
	Type Node
}

// Collection is a value written as its parts: a record, a list or a map.
type Collection struct {
	Span
	// Type is nil when the source leaves it out.
	Type  Node
	Items []Node
}

// Pair is a Collection's item with its key or field name.
type Pair struct {
	Span
	Key, Value Node
}

// Group is syntax with no shape of its own, such as a block or an operator.
type Group struct {
	Span
	Inner []Node
	// Scope reports that names declared inside end with the group.
	Scope bool
}

// Parts returns nothing: an import holds no other shape.
func (*Import) Parts() []Node { return nil }

// Parts returns the receiver, type parameters, parameters, results and body.
func (f *Func) Parts() []Node {
	var out []Node
	if f.Receiver != nil {
		out = append(out, f.Receiver)
	}
	out = appendParams(out, f.TypeParams)
	return appendBody(f.appendTo(out), f.Body)
}

// Parts returns the parameters, results and body.
func (l *Lambda) Parts() []Node { return appendBody(l.appendTo(nil), l.Body) }

// Parts returns the type parameters and the type.
func (t *TypeDef) Parts() []Node { return appendNode(appendParams(nil, t.TypeParams), t.Type) }

// Parts returns the type and the values.
func (v *ValueDef) Parts() []Node { return append(appendNode(nil, v.Type), v.Values...) }

// Parts returns the type.
func (p *Param) Parts() []Node { return appendNode(nil, p.Type) }

// Parts returns the type and the tag.
func (f *Field) Parts() []Node {
	out := appendNode(nil, f.Type)
	if f.Tag != nil {
		out = append(out, f.Tag)
	}
	return out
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

// Parts returns the targets and the values.
func (a *Assign) Parts() []Node { return joinNodes(a.Targets, a.Values) }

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
