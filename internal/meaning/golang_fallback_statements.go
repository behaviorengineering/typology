package meaning

import (
	"go/ast"
	"go/token"
)

func (l *astLowering) statements(list []ast.Stmt) []Node {
	var out []Node
	for _, s := range list {
		if d, ok := s.(*ast.DeclStmt); ok {
			if group, ok := d.Decl.(*ast.GenDecl); ok {
				out = append(out, l.specs(group)...)
			}
			continue
		}
		if n := l.statement(s); n != nil {
			out = append(out, n)
		}
	}
	return out
}

// statement returns nil for an empty statement.
func (l *astLowering) statement(s ast.Stmt) Node {
	switch v := s.(type) {
	case nil, *ast.EmptyStmt:
		return nil
	case *ast.ExprStmt:
		return l.expr(v.X)
	case *ast.AssignStmt:
		return l.assign(v)
	case *ast.ReturnStmt:
		return &Return{Span: l.span(v), Values: l.exprs(v.Results)}
	case *ast.GoStmt:
		return &Background{Span: l.span(v), Call: l.expr(v.Call)}
	case *ast.SendStmt:
		return &Channel{Span: l.span(v), Inner: []Node{l.expr(v.Chan), l.expr(v.Value)}}
	case *ast.SelectStmt:
		c := &Channel{Span: l.span(v)}
		for _, one := range l.cases(v.Body) {
			c.Inner = append(c.Inner, one)
		}
		return c
	case *ast.SwitchStmt:
		return l.branch(v)
	case *ast.TypeSwitchStmt:
		return l.typeBranch(v)
	}
	return l.block(s)
}

// block lowers the statements that have no shape of their own.
func (l *astLowering) block(s ast.Stmt) Node {
	g := &Group{Span: l.span(s)}
	switch v := s.(type) {
	case *ast.BlockStmt:
		g.Scope, g.Inner = true, l.statements(v.List)
	case *ast.IfStmt:
		g.Scope = true
		g.Inner = append(appendNode(nil, l.statement(v.Init)), l.expr(v.Cond), l.statement(v.Body))
		g.Inner = appendNode(g.Inner, l.statement(v.Else))
	case *ast.ForStmt:
		g.Scope = true
		g.Inner = append(l.forClause(v), l.statement(v.Body))
	case *ast.RangeStmt:
		g.Scope = true
		g.Inner = []Node{l.rangeClause(v), l.statement(v.Body)}
	case *ast.IncDecStmt:
		g.Inner = []Node{l.expr(v.X)}
	case *ast.DeferStmt:
		g.Inner = []Node{l.expr(v.Call)}
	case *ast.LabeledStmt:
		g.Inner = append([]Node{&Group{Span: l.span(v.Label)}}, l.statements([]ast.Stmt{v.Stmt})...)
	case *ast.BranchStmt:
		if v.Label != nil {
			g.Inner = []Node{&Group{Span: l.span(v.Label)}}
		}
	}
	return g
}

func (l *astLowering) assign(v *ast.AssignStmt) Node {
	targets, values := l.exprs(v.Lhs), l.exprs(v.Rhs)
	if v.Tok != token.ASSIGN && v.Tok != token.DEFINE {
		return &Group{Span: l.span(v), Inner: joinNodes(targets, values)}
	}
	return &Assign{Span: l.span(v), Targets: targets, Values: values, Declares: v.Tok == token.DEFINE}
}

func (l *astLowering) forClause(v *ast.ForStmt) []Node {
	out := appendNode(nil, l.statement(v.Init))
	if v.Cond != nil {
		out = append(out, l.expr(v.Cond))
	}
	return appendNode(out, l.statement(v.Post))
}

func (l *astLowering) rangeClause(v *ast.RangeStmt) Node {
	if v.Key == nil {
		return &Group{Span: l.between(v.Range, v.X.End()), Inner: []Node{l.expr(v.X)}}
	}
	targets := []Node{l.expr(v.Key)}
	if v.Value != nil {
		targets = append(targets, l.expr(v.Value))
	}
	return &Assign{
		Span: l.between(v.Key.Pos(), v.X.End()), Targets: targets, Values: []Node{l.expr(v.X)},
		Declares: v.Tok == token.DEFINE, Each: true,
	}
}

func (l *astLowering) branch(v *ast.SwitchStmt) *Switch {
	s := &Switch{Span: l.span(v), Init: l.statement(v.Init), Cases: l.cases(v.Body)}
	if v.Tag != nil {
		s.On = l.expr(v.Tag)
	}
	return s
}

func (l *astLowering) typeBranch(v *ast.TypeSwitchStmt) *Switch {
	s := &Switch{Span: l.span(v), Init: l.statement(v.Init), On: l.statement(v.Assign), Cases: l.cases(v.Body)}
	for i, one := range v.Body.List {
		if c, ok := one.(*ast.CaseClause); ok {
			s.Cases[i].Values = l.types(c.List)
		}
	}
	return s
}

func (l *astLowering) cases(body *ast.BlockStmt) []*Case {
	var out []*Case
	for _, one := range body.List {
		c := &Case{Span: l.span(one)}
		switch v := one.(type) {
		case *ast.CaseClause:
			c.Values, c.Body = l.exprs(v.List), l.statements(v.Body)
		case *ast.CommClause:
			c.Body = append(appendNode(nil, l.statement(v.Comm)), l.statements(v.Body)...)
		}
		out = append(out, c)
	}
	return out
}
