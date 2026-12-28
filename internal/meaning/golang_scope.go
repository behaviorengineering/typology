package meaning

// goScope holds the names declared in one block of a Go file.
type goScope struct {
	names map[string]Node
	outer *goScope
}

func (s *goScope) open() *goScope { return &goScope{names: map[string]Node{}, outer: s} }

// declare adds a name unless the block already has it, and returns the node
// that declares it.
func (s *goScope) declare(name string, by Node) Node {
	if name == "_" {
		return by
	}
	if first, ok := s.names[name]; ok {
		return first
	}
	s.names[name] = by
	return by
}

func (s *goScope) link(n *Name) {
	if n.Text == "_" {
		return
	}
	for at := s; at != nil; at = at.outer {
		if by, ok := at.names[n.Text]; ok {
			n.Decl = by
			return
		}
	}
}

// linkGoNames sets every name's Decl by Go's scoping rules.
func linkGoNames(f *File) {
	file := (*goScope)(nil).open()
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *Func:
			if d.Receiver == nil && d.Name != "init" {
				file.declare(d.Name, d)
			}
		case *TypeDef:
			file.declare(d.Name, d)
		case *ValueDef:
			file.declareAll(d.Names, d)
		}
	}
	for _, decl := range f.Decls {
		file.visit(decl)
	}
}

func (s *goScope) declareAll(names []string, by Node) {
	for _, name := range names {
		s.declare(name, by)
	}
}

func (s *goScope) visitAll(nodes []Node) {
	for _, n := range nodes {
		s.visit(n)
	}
}

func (s *goScope) visit(n Node) {
	switch v := n.(type) {
	case nil:
	case *Name:
		s.link(v)
	case *Type:
		if v.Package != nil {
			s.link(v.Package)
		}
		s.visitAll(v.Inner)
	case *Func:
		s.open().function(v)
	case *Lambda:
		inner := s.open()
		inner.signature(v.Signature, nil)
		inner.body(v.Body)
	case *TypeDef:
		// The type's own name is already in scope inside it.
		s.declare(v.Name, v)
		inner := s.open()
		inner.typeParams(v.TypeParams)
		inner.visit(v.Type)
	case *ValueDef:
		s.visitAll(v.Values)
		s.visit(v.Type)
		s.declareAll(v.Names, v)
	case *Assign:
		s.assign(v)
	case *Switch:
		inner := s.open()
		inner.visit(v.Init)
		inner = inner.open()
		inner.visit(v.On)
		for _, c := range v.Cases {
			inner.visit(c)
		}
	case *Case:
		s.visitAll(v.Values)
		s.open().visitAll(v.Body)
	case *Group:
		if v.Scope {
			s = s.open()
		}
		s.visitAll(v.Inner)
	default:
		s.visitAll(n.Parts())
	}
}

func (s *goScope) function(fn *Func) {
	if fn.Receiver != nil {
		// A generic receiver's type arguments declare names, but Go's own
		// parser links nothing to them.
		if typ, ok := fn.Receiver.Type.(*Type); ok {
			for _, arg := range typ.Deref().Inner {
				if param, ok := arg.(*Type); ok && param.Form == FormNamed {
					s.names[param.Name] = nil
				}
			}
		}
		s.visit(fn.Receiver.Type)
	}
	s.typeParams(fn.TypeParams)
	s.signature(fn.Signature, fn.Receiver)
	s.body(fn.Body)
}

// signature reads every type before it declares a name, because a parameter is
// not in scope in the signature itself.
func (s *goScope) signature(sig Signature, receiver *Param) {
	all := append(append(make([]*Param, 0, len(sig.Params)+len(sig.Results)), sig.Params...), sig.Results...)
	for _, p := range all {
		s.visit(p.Type)
	}
	if receiver != nil {
		s.declareAll(receiver.Names, receiver)
	}
	for _, p := range all {
		s.declareAll(p.Names, p)
	}
}

func (s *goScope) typeParams(params []*Param) {
	for _, p := range params {
		s.declareAll(p.Names, p)
	}
	for _, p := range params {
		s.visit(p.Type)
	}
}

// body shares the parameters' block.
func (s *goScope) body(body *Group) {
	if body != nil {
		s.visitAll(body.Inner)
	}
}

func (s *goScope) assign(a *Assign) {
	s.visitAll(a.Values)
	for _, target := range a.Targets {
		if name, ok := target.(*Name); ok && a.Declares {
			// A variable the block already has is assigned, not declared again.
			name.Decl = s.declare(name.Text, a)
			continue
		}
		s.visit(target)
	}
}
