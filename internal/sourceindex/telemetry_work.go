package sourceindex

import (
	"strconv"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// TelemetrySigns says how much of a Go package that imports a telemetry library
// is telemetry. The OpenTelemetry Collector does not count: a package built on
// it handles telemetry as its product, not its own program's telemetry.
type TelemetrySigns struct {
	// Providers counts the places that build or set the tracing, metrics or
	// logging provider of the whole program.
	Providers int `json:"providers,omitempty"`
	// Funcs are the exported functions and methods, and Gives those of them
	// that return a type from a telemetry library.
	Funcs int `json:"funcs,omitempty"`
	Gives int `json:"gives,omitempty"`
	// Lines sizes the statements and package variables that use telemetry
	// against AllLines, all functions and those variables.
	Lines    int `json:"lines,omitempty"`
	AllLines int `json:"allLines,omitempty"`
}

// The parts of a package that make it telemetry, each as one in so many.
const (
	minGivesShare        = 5
	minTelemetryShare    = 2
	minTelemetryMayShare = 5
)

type telemetryCall int

const (
	telemetryNo telemetryCall = iota
	telemetryDoubt
	telemetryYes
)

// judgeTelemetry reports whether telemetry is what the package is for, or only
// something it reports about itself. Signs that were not read are no reason to
// doubt.
//
// The rule was drafted on 62 packages of open-source Go projects and tested on
// 58 others. Of the 18 it kept there, 15 were telemetry and 2 partly.
func (s *TelemetrySigns) judgeTelemetry() telemetryCall {
	switch {
	case s == nil, s.Providers > 0,
		s.Gives > 0 && s.Gives*minGivesShare >= s.Funcs,
		s.Lines > 0 && s.Lines*minTelemetryShare >= s.AllLines:
		return telemetryYes
	case s.Lines > 0 && s.Lines*minTelemetryMayShare >= s.AllLines:
		return telemetryDoubt
	default:
		return telemetryNo
	}
}

// settleTelemetry publishes a doubtful Go telemetry package as unknown, so no
// cable is judged on it.
func settleTelemetry(ev PackageEvidence, evidence []string) RoleNode {
	node := RoleNode{
		Path: normalizePath(ev.Path), Role: RoleObservability, Confidence: confidenceStage1,
		Evidence: evidence, InspectedStage: 1,
	}
	if s := ev.TelemetrySigns; s.judgeTelemetry() == telemetryDoubt {
		node.Role, node.CandidateRole, node.Confidence = RoleUnknown, RoleObservability, confidenceConflict
		node.Evidence = append(node.Evidence, "telemetry_lines:"+strconv.Itoa(s.Lines)+"/"+strconv.Itoa(s.AllLines))
	}
	return node
}

// isTelemetryLibrary reports an import path of OpenTelemetry or the Prometheus
// client, without the OpenTelemetry Collector.
func isTelemetryLibrary(path string) bool {
	return strings.HasPrefix(path, "go.opentelemetry.io/") && !strings.HasPrefix(path, "go.opentelemetry.io/collector") ||
		strings.HasPrefix(path, "github.com/prometheus/client_golang")
}

// telemetryProviders build or set what the whole program reports through.
var telemetryProviders = nameSet("NewTracerProvider NewMeterProvider NewLoggerProvider " +
	"SetTracerProvider SetMeterProvider SetLoggerProvider SetTextMapPropagator")

// telemetrySignsOf reads the files of a package that imports a telemetry
// library. Values are followed by name across the package.
func telemetrySignsOf(files []*meaning.File) *TelemetrySigns {
	signs, held := &TelemetrySigns{}, telemetryNames(files)
	for _, f := range files {
		walkTree(f, func(n meaning.Node) {
			if m, ok := n.(*meaning.Member); ok {
				if from, name := treeImported(m); isTelemetryLibrary(from) && hasName(telemetryProviders, name) {
					signs.Providers++
				}
			}
		})
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *meaning.Func:
				signs.addFunc(d, held)
			case *meaning.ValueDef:
				if !d.Constant && held.touches(d) {
					signs.Lines += d.Lines()
					signs.AllLines += d.Lines()
				}
			}
		}
	}
	return signs
}

func (s *TelemetrySigns) addFunc(fn *meaning.Func, held telemetryHeld) {
	if isExportedGoName(fn.Name) {
		s.Funcs++
		for _, r := range fn.Results {
			if mentionsTelemetry(r) {
				s.Gives++
				break
			}
		}
	}
	if fn.Body == nil {
		return
	}
	s.AllLines += fn.Lines()
	lines := map[int]struct{}{}
	for _, p := range append(append([]*meaning.Param(nil), fn.Params...), fn.Results...) {
		held.mark(p, nil, lines)
	}
	held.mark(fn.Body, nil, lines)
	s.Lines += len(lines)
}

// telemetryHeld are the names of variables, parameters and fields that hold
// something from a telemetry library.
type telemetryHeld map[string]struct{}

func (h telemetryHeld) hold(names ...string) {
	for _, name := range names {
		if name != "_" && name != "err" && name != "ctx" {
			h[name] = struct{}{}
		}
	}
}

func telemetryNames(files []*meaning.File) telemetryHeld {
	held := telemetryHeld{}
	for _, f := range files {
		walkTree(f, func(n meaning.Node) {
			switch v := n.(type) {
			case *meaning.Param:
				if !isFuncType(v.Type) && mentionsTelemetry(v.Type) {
					held.hold(v.Names...)
				}
			case *meaning.Field:
				if !isFuncType(v.Type) && mentionsTelemetry(v.Type) {
					held.hold(v.Names...)
				}
			case *meaning.ValueDef:
				if mentionsTelemetry(v) {
					held.hold(v.Names...)
				}
			case *meaning.Assign:
				held.holdResults(v)
			}
		})
	}
	// A span comes from a tracer, which can be declared in any file.
	for _, f := range files {
		walkTree(f, func(n meaning.Node) {
			if a, ok := n.(*meaning.Assign); ok {
				held.holdSpan(a)
			}
		})
	}
	return held
}

// holdResults takes the names that get the result of a telemetry library's
// call, such as reg in reg := prometheus.NewRegistry().
func (h telemetryHeld) holdResults(a *meaning.Assign) {
	for _, value := range a.Values {
		call, ok := value.(*meaning.Call)
		if !ok || !mentionsTelemetry(call.Callee) {
			continue
		}
		for _, target := range a.Targets {
			if name, ok := target.(*meaning.Name); ok {
				h.hold(name.Text)
			}
		}
	}
}

// holdSpan takes span from ctx, span := tracer.Start(ctx, "load").
func (h telemetryHeld) holdSpan(a *meaning.Assign) {
	if len(a.Values) != 1 || len(a.Targets) != 2 {
		return
	}
	call, ok := a.Values[0].(*meaning.Call)
	if !ok {
		return
	}
	start, ok := call.Callee.(*meaning.Member)
	if !ok || start.Name != "Start" || !h.touches(start.Of) {
		return
	}
	if name, ok := a.Targets[1].(*meaning.Name); ok {
		h.hold(name.Text)
	}
}

// names reports a node that itself names the library or a held value.
func (h telemetryHeld) names(n meaning.Node) bool {
	switch v := n.(type) {
	case *meaning.Name:
		return hasName(h, v.Text)
	case *meaning.Member:
		if hasName(h, v.Name) {
			return true
		}
	case *meaning.Param:
		for _, name := range v.Names {
			if hasName(h, name) {
				return true
			}
		}
	}
	from, _ := treeImported(n)
	return isTelemetryLibrary(from)
}

func (h telemetryHeld) touches(n meaning.Node) bool {
	if v, ok := n.(*meaning.ValueDef); ok {
		for _, name := range v.Names {
			if hasName(h, name) {
				return true
			}
		}
	}
	found := false
	meaning.Walk(n, func(part meaning.Node) bool {
		found = found || h.names(part)
		return !found
	})
	return found
}

// mark records the lines of each statement in n that uses telemetry. A
// statement that holds a function is judged by the statements inside, because
// the function can be most of a program's work. The statement n is in, if any, is passed down.
func (h telemetryHeld) mark(n, statement meaning.Node, lines map[int]struct{}) {
	if statement == nil && isPlainStatement(n) {
		statement = n
	}
	if h.names(n) {
		span := n.Source()
		if statement != nil {
			span = statement.Source()
		}
		for l := span.FirstLine; l <= span.LastLine; l++ {
			lines[l] = struct{}{}
		}
	}
	for _, part := range n.Parts() {
		h.mark(part, statement, lines)
	}
}

// isPlainStatement reports a statement with no function inside it.
func isPlainStatement(n meaning.Node) bool {
	switch n.(type) {
	case *meaning.Assign, *meaning.Return, *meaning.ValueDef, *meaning.Call, *meaning.Background:
	default:
		return false
	}
	plain := true
	meaning.Walk(n, func(part meaning.Node) bool {
		if _, ok := part.(*meaning.Lambda); ok {
			plain = false
		}
		return plain
	})
	return plain
}

// isFuncType reports a function type written out, such as func(string) error.
func isFuncType(n meaning.Node) bool {
	t, ok := n.(*meaning.Type)
	if !ok || t.Form != meaning.FormOther {
		return false
	}
	for _, part := range t.Inner {
		if _, ok := part.(*meaning.Param); ok {
			return true
		}
	}
	return false
}

// mentionsTelemetry reports a name from a telemetry library anywhere in n.
func mentionsTelemetry(n meaning.Node) bool {
	return telemetryHeld(nil).touches(n)
}
