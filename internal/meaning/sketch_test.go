package meaning_test

import (
	"fmt"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// sketch writes a node as a short line, so a test can state a whole shape.
func sketch(n meaning.Node) string {
	switch v := n.(type) {
	case nil:
		return "-"
	case *meaning.Import:
		out := "import " + strings.Repeat(".", v.Level) + v.Path
		if v.Alias {
			out += " as " + v.Name
		}
		if v.TypesOnly {
			out += " (types)"
		}
		return out + sketchMembers(v.Members)
	case *meaning.Export:
		out := "export"
		if v.Default {
			out += " default"
		}
		if v.From != nil {
			out += " " + sketch(v.From)
		}
		return strings.TrimSuffix(out+sketchMembers(v.Members)+" "+sketchAll(v.Decls), " ")
	case *meaning.Func:
		out := fmt.Sprintf("func %s(%s)%s %s@%s", v.Name, sketchParams(v.Params), sketchParams(v.Results), sketch(v.Body), sketchAll(v.Decorators))
		if v.Abstract {
			out = "abstract " + out
		}
		return out
	case *meaning.Field:
		out := fmt.Sprintf("field %s:%s@%s", strings.Join(v.Names, " "), sketch(v.Type), sketchAll(v.Decorators))
		if v.Value != nil {
			out += "=" + sketch(v.Value)
		}
		return out
	case *meaning.Type:
		return sketchType(v)
	case *meaning.Assertion:
		return fmt.Sprintf("(%s as %s)", sketch(v.Value), sketch(v.Type))
	case *meaning.Param:
		return sketchParams([]*meaning.Param{v})
	case *meaning.Lambda:
		if len(v.TypeParams) > 0 {
			return fmt.Sprintf("lambda[%s](%s) %s", sketchParams(v.TypeParams), sketchParams(v.Params), sketch(v.Body))
		}
		return fmt.Sprintf("lambda(%s) %s", sketchParams(v.Params), sketch(v.Body))
	case *meaning.TypeDef:
		if v.Body == nil {
			out := fmt.Sprintf("type %s[%s]", v.Name, sketchParams(v.TypeParams))
			if len(v.Bases) > 0 {
				out += "(" + sketchAll(v.Bases) + ")"
			}
			return out + " = " + sketch(v.Type)
		}
		return fmt.Sprintf("class %s[%s](%s) %s@%s", v.Name, sketchParams(v.TypeParams), sketchAll(v.Bases), sketch(v.Body), sketchAll(v.Decorators))
	case *meaning.Call:
		out := sketch(v.Callee)
		if v.New {
			out = "new " + out
		}
		if len(v.TypeArgs) > 0 {
			out += "<" + sketchAll(v.TypeArgs) + ">"
		}
		return fmt.Sprintf("%s(%s)", out, sketchAll(v.Args))
	case *meaning.Member:
		return sketch(v.Of) + "." + v.Name
	case *meaning.Name:
		return v.Text
	case *meaning.Literal:
		if v.Kind == meaning.LiteralString {
			return fmt.Sprintf("%q", v.Value)
		}
		return fmt.Sprintf("%d:%s", v.Kind, v.Value)
	case *meaning.Assign:
		kind := "="
		if v.Each {
			kind = "in"
		}
		if v.Elsewhere {
			kind = "elsewhere"
		}
		return fmt.Sprintf("{%s:%s %s %s}", sketchAll(v.Targets), sketch(v.Type), kind, sketchAll(v.Values))
	case *meaning.Return:
		return "return " + sketchAll(v.Values)
	case *meaning.Switch:
		out := "switch " + sketch(v.On)
		for _, c := range v.Cases {
			out += " " + sketch(c)
		}
		return out
	case *meaning.Case:
		return fmt.Sprintf("case(%s){%s}", sketchAll(v.Values), sketchAll(v.Body))
	case *meaning.Collection:
		out := "[" + sketchAll(v.Items) + "]"
		if v.Type != nil {
			out = sketch(v.Type) + out
		}
		return out
	case *meaning.Pair:
		return sketch(v.Key) + ":" + sketch(v.Value)
	case *meaning.Index:
		return fmt.Sprintf("%s[%s]", sketch(v.Of), sketchAll(v.At))
	case *meaning.Operation:
		return fmt.Sprintf("<%s stores=%t %s>", v.Op, v.Stores, sketchAll(v.Operands))
	case *meaning.Spread:
		return "*" + sketch(v.Of)
	case *meaning.Outer:
		return fmt.Sprintf("outer %v module=%t", v.Names, v.Module)
	case *meaning.Group:
		if v == nil {
			return "-"
		}
		if v.Block {
			return "{" + sketchAll(v.Inner) + "}"
		}
		return "(" + sketchAll(v.Inner) + ")"
	}
	return fmt.Sprintf("%T", n)
}

func sketchAll(nodes []meaning.Node) string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, sketch(n))
	}
	return strings.Join(out, ", ")
}

func sketchParams(params []*meaning.Param) string {
	out := make([]string, 0, len(params))
	for _, p := range params {
		text := strings.Join(p.Names, " ") + ":" + sketch(p.Type)
		if p.Pattern != nil {
			text = sketch(p.Pattern) + text
		}
		if p.Keeps {
			text = "keeps " + text
		}
		if p.Rest {
			text = "*" + text
		}
		if p.Default != nil {
			text += "=" + sketch(p.Default)
		}
		if len(p.Decorators) > 0 {
			text += "@" + sketchAll(p.Decorators)
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func sketchMembers(members []meaning.ImportMember) string {
	out := ""
	for _, m := range members {
		out += " " + m.Name + ">" + m.Local
		if m.TypeOnly {
			out += "(type)"
		}
	}
	return out
}

func sketchType(t *meaning.Type) string {
	name := map[meaning.Form]string{
		meaning.FormOther: "other", meaning.FormNamed: t.Name, meaning.FormPointer: "pointer", meaning.FormRecord: "record",
		meaning.FormInterface: "interface", meaning.FormList: "list", meaning.FormMap: "map", meaning.FormOf: "typeof",
	}[t.Form]
	if t.Package != nil {
		name = t.Package.Text + "." + name
	}
	if t.From != "" {
		name = t.From + "#" + name
	}
	if len(t.Inner) == 0 {
		return name
	}
	return name + "<" + sketchAll(t.Inner) + ">"
}
