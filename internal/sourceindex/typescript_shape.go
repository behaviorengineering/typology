package sourceindex

import (
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// tsShapes collects what the files of one TypeScript package define, import
// and call.
type tsShapes struct {
	ev *PackageEvidence
	// src is the file being read.
	src                   []byte
	decls, funcs, methods map[string]struct{}
	imports               map[string]struct{}
	// bodies stays empty unless keepBodies is set.
	bodies     []SymbolBody
	keepBodies bool
}

func newTSShapes(ev *PackageEvidence, keepBodies bool) *tsShapes {
	return &tsShapes{
		ev: ev, keepBodies: keepBodies,
		decls: map[string]struct{}{}, funcs: map[string]struct{}{}, methods: map[string]struct{}{},
		imports: map[string]struct{}{},
	}
}

// tsPlace is where in a file a shape sits.
type tsPlace struct {
	// exported reports a shape inside an export and outside any block.
	exported bool
	// class is the innermost named class around the shape.
	class string
	// member reports a shape held directly by a class or an object.
	member bool
}

// add reads one file.
func (s *tsShapes) add(f *meaning.File, src []byte) {
	s.src = src
	for _, decl := range f.Decls {
		s.read(decl, tsPlace{})
	}
}

func (s *tsShapes) readAll(list []meaning.Node, at tsPlace) {
	for _, n := range list {
		s.read(n, at)
	}
}

func (s *tsShapes) read(n meaning.Node, at tsPlace) {
	for _, d := range tsDecorators(n) {
		s.decorator(d)
	}
	inside := tsPlace{exported: at.exported, class: at.class}
	switch v := n.(type) {
	case *meaning.Import:
		s.addImport(v.Path)
		markTypeScriptImport(s.ev, v.Path)
		return
	case *meaning.Export:
		if v.From != nil {
			s.addImport(v.From.Path)
		}
		inside.exported = true
		s.readAll(v.Decls, inside)
		return
	case *meaning.TypeDef:
		s.typeDef(v, inside)
		return
	case *meaning.Collection:
		if v.Type != nil {
			s.read(v.Type, inside)
		}
		inside.member = true
		s.readAll(v.Items, inside)
		return
	case *meaning.Group:
		// Definitions inside a block are local, even when the function or
		// class around it is exported.
		inside.exported = inside.exported && !v.Block
	case *meaning.Func:
		s.function(v, at)
	case *meaning.Field:
		if at.member {
			s.member(v.Names[0], at)
		}
	case *meaning.Assign:
		if v.Declares && at.exported {
			s.variable(v)
		}
	case *meaning.Call:
		s.call(v)
	}
	s.readAll(n.Parts(), inside)
}

func (s *tsShapes) typeDef(d *meaning.TypeDef, at tsPlace) {
	if d.Name != "" && at.exported {
		s.decls[d.Name] = struct{}{}
		s.body(d.Name, "type", d)
	}
	if d.Body == nil {
		if tsLooksLikeData(d) {
			s.ev.JSONTags = true
		}
		s.readAll(d.Parts(), at)
		return
	}
	if d.Name != "" {
		at.class = d.Name
		if strings.HasSuffix(d.Name, "Client") {
			s.ev.ClientConstructor = true
		}
	}
	s.readAll(d.Decorators, at)
	s.readAll(d.Bases, at)
	at.member = true
	s.readAll(d.Body.Inner, at)
}

func (s *tsShapes) function(f *meaning.Func, at tsPlace) {
	if at.member {
		if f.Body != nil || f.Abstract {
			s.member(f.Name, at)
		}
		return
	}
	if at.exported && f.Body != nil && f.Name != "" {
		s.funcs[f.Name] = struct{}{}
		s.body(f.Name, "func", f)
		collectRoleFuncName(f.Name, s.ev)
	}
}

// member records a method or field of a class, or a method of an object.
func (s *tsShapes) member(name string, at tsPlace) {
	if at.exported && at.class != "" && name != "" {
		s.methods[at.class+"."+name] = struct{}{}
		collectRoleFuncName(name, s.ev)
	}
	if name == mainName && at.class == "" {
		s.ev.HasMain = true
	}
}

func (s *tsShapes) variable(a *meaning.Assign) {
	name := tsVariableName(a, s.src)
	if name == "" {
		return
	}
	if tsAssignedFunc(a) != nil {
		s.funcs[name] = struct{}{}
		s.body(name, "func", a)
		return
	}
	s.decls[name] = struct{}{}
	s.body(name, "value", a)
}

func (s *tsShapes) call(c *meaning.Call) {
	if c.New {
		return
	}
	name, member := c.CalleeName()
	if !member && (name == "require" || name == "import") {
		if spec := firstTSStringArg(c); spec != "" {
			s.addImport(spec)
			markTypeScriptImport(s.ev, spec)
		}
		return
	}
	ApplyTypeScriptHTTPCall(s.ev, name)
}

func firstTSStringArg(c *meaning.Call) string {
	for _, arg := range c.Args {
		if lit, ok := arg.(*meaning.Literal); ok && lit.Kind == meaning.LiteralString {
			return strings.TrimSpace(lit.Value)
		}
	}
	return ""
}

func (s *tsShapes) decorator(d meaning.Node) {
	text := strings.ToLower(tsSource(s.src, d))
	for _, route := range []string{"get(", "post(", "controller(", "put(", "patch(", "delete("} {
		if strings.Contains(text, route) {
			ApplyTypeScriptHTTPCall(s.ev, "get")
			return
		}
	}
}

func (s *tsShapes) addImport(spec string) {
	if spec != "" {
		s.imports[spec] = struct{}{}
	}
}

func (s *tsShapes) body(name, kind string, n meaning.Node) {
	if s.keepBodies {
		s.bodies = append(s.bodies, SymbolBody{Name: name, Kind: kind, Source: tsSource(s.src, n)})
	}
}

// tsSource returns the text a node was read from.
func tsSource(src []byte, n meaning.Node) string {
	span := n.Source()
	return string(src[span.Start:span.End])
}

// tsLooksLikeData reports an interface or type that declares data fields,
// rather than only methods.
func tsLooksLikeData(d *meaning.TypeDef) bool {
	found := false
	meaning.Walk(d, func(n meaning.Node) bool {
		if _, ok := n.(*meaning.Field); ok {
			found = true
		}
		return !found
	})
	return found
}
