package sourceindex

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// What a global accessor of a framework container's package hands out.
const (
	// HandsOutContainer is the framework container itself, such as
	// func GetContainer() *dig.Container.
	HandsOutContainer = "container"
	// HandsOutService is whatever service the caller names, such as
	// func Get[T any]() T.
	HandsOutService = "service"
	// HandsOutHolder is a type of the package that keeps the container.
	HandsOutHolder = "holder"
	// HandsOutOther is a value that is not the container, such as a start time.
	HandsOutOther = "other"
)

// ContainerSigns says how a Go package that keeps a framework container hands
// it out, and how much of the package is about the container.
type ContainerSigns struct {
	// Accessors maps each global accessor to what it hands out.
	Accessors map[string]string `json:"accessors,omitempty"`
	// WireLines and FuncLines size the functions that touch the framework or a
	// value that holds its container against all functions.
	WireLines int `json:"wireLines,omitempty"`
	FuncLines int `json:"funcLines,omitempty"`
}

// minWireShare is the part of a container package's function lines that touch
// the container, as one in so many.
const minWireShare = 5

// doubtful reports a package that may be ordinary code which happens to keep a
// container: its accessors hand out its own type and nothing else of the
// container, and few of its lines touch the container.
//
// The rule was drafted on 39 container findings in open-source Go projects. It
// makes 3 of them doubtful, all false and all into one package.
func (s *ContainerSigns) doubtful() bool {
	if s == nil || s.WireLines*minWireShare >= s.FuncLines {
		return false
	}
	holder := false
	for _, kind := range s.Accessors {
		switch kind {
		case HandsOutContainer, HandsOutService:
			return false
		case HandsOutHolder:
			holder = true
		}
	}
	return holder
}

// evidence lists the traces behind a doubt.
func (s *ContainerSigns) evidence() []string {
	return []string{"container_lines:" + strconv.Itoa(s.WireLines) + "/" + strconv.Itoa(s.FuncLines)}
}

// settleContainer publishes a doubtful Go container as unknown, so no cable is
// judged on it.
func settleContainer(path string, ev PackageEvidence) RoleNode {
	node := RoleNode{
		Path: path, Role: RoleContainer, Confidence: confidenceStage1,
		Evidence: containerEvidence(ev), InspectedStage: 1,
	}
	if ev.Language == LangGo && !hasServiceBag(ev) && ev.ContainerSigns.doubtful() {
		node.Role, node.CandidateRole, node.Confidence = RoleUnknown, RoleContainer, confidenceConflict
		node.Evidence = append(node.Evidence, ev.ContainerSigns.evidence()...)
	}
	return node
}

// containerSignsOf reads the files of a package that keeps a framework
// container. Values are followed by name across the package.
func containerSignsOf(files []*meaning.File, accessors []string) *ContainerSigns {
	held, holders := containerNames(files)
	signs := &ContainerSigns{}
	kinds := map[string]string{}
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*meaning.Func)
			if !ok {
				continue
			}
			if fn.Receiver == nil {
				kinds[fn.Name] = handsOut(fn, holders)
			}
			if fn.Body == nil {
				continue
			}
			signs.FuncLines += fn.Lines()
			if touchesContainer(fn, held) {
				signs.WireLines += fn.Lines()
			}
		}
	}
	for _, name := range accessors {
		if signs.Accessors == nil {
			signs.Accessors = map[string]string{}
		}
		signs.Accessors[name] = kinds[name]
	}
	return signs
}

// containerNames returns the names of variables, parameters and fields that
// hold something from a container framework, and the struct types with such a
// field.
func containerNames(files []*meaning.File) (held, holders map[string]struct{}) {
	held, holders = map[string]struct{}{}, map[string]struct{}{}
	hold := func(names []string) {
		for _, name := range names {
			held[name] = struct{}{}
		}
	}
	for _, f := range files {
		walkTree(f, func(n meaning.Node) {
			switch v := n.(type) {
			case *meaning.Param:
				if mentionsFramework(v.Type) {
					hold(v.Names)
				}
			case *meaning.Field:
				if mentionsFramework(v.Type) {
					hold(v.Names)
				}
			case *meaning.ValueDef:
				if mentionsFramework(v.Type) || anyMentionsFramework(v.Values) {
					hold(v.Names)
				}
			case *meaning.Assign:
				hold(assignedFromFramework(v))
			case *meaning.TypeDef:
				if keepsFramework(v) {
					holders[v.Name] = struct{}{}
				}
			}
		})
	}
	return held, holders
}

// assignedFromFramework returns the names that take the result of a framework
// call, such as c in c := dig.New().
func assignedFromFramework(a *meaning.Assign) []string {
	var names []string
	for i, value := range a.Values {
		call, ok := value.(*meaning.Call)
		if !ok || i >= len(a.Targets) || !mentionsFramework(call.Callee) {
			continue
		}
		if name, ok := a.Targets[i].(*meaning.Name); ok && name.Text != "_" && name.Text != "err" {
			names = append(names, name.Text)
		}
	}
	return names
}

// keepsFramework reports a struct with a field from a container framework.
func keepsFramework(d *meaning.TypeDef) bool {
	st, ok := d.Type.(*meaning.Type)
	if !ok || st.Form != meaning.FormRecord {
		return false
	}
	for _, part := range st.Inner {
		if field, ok := part.(*meaning.Field); ok && mentionsFramework(field.Type) {
			return true
		}
	}
	return false
}

func anyMentionsFramework(nodes []meaning.Node) bool {
	for _, n := range nodes {
		if mentionsFramework(n) {
			return true
		}
	}
	return false
}

// mentionsFramework reports a name from a container framework anywhere in n.
func mentionsFramework(n meaning.Node) bool {
	if n == nil {
		return false
	}
	found := false
	meaning.Walk(n, func(part meaning.Node) bool {
		from, _ := treeImported(part)
		_, framework := diFrameworkConstructors[from]
		found = found || framework
		return !found
	})
	return found
}

// touchesContainer reports a function that names the framework or a value that
// holds something from it.
func touchesContainer(fn *meaning.Func, held map[string]struct{}) bool {
	found := false
	meaning.Walk(fn, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Name:
			_, ok := held[v.Text]
			found = found || ok
		case *meaning.Member:
			_, ok := held[v.Name]
			found = found || ok
		}
		return !found
	})
	return found || mentionsFramework(fn)
}

// handsOut says what a function's results give its caller.
func handsOut(fn *meaning.Func, holders map[string]struct{}) string {
	kind := HandsOutOther
	if len(fn.TypeParams) > 0 {
		kind = HandsOutService
	}
	for _, r := range fn.Results {
		if mentionsFramework(r.Type) {
			return HandsOutContainer
		}
		if kind == HandsOutOther && namesHolder(r.Type, holders) {
			kind = HandsOutHolder
		}
	}
	return kind
}

// namesHolder reports a type of the same package that keeps the container, or
// that is named like one.
func namesHolder(typ meaning.Node, holders map[string]struct{}) bool {
	found := false
	meaning.Walk(typ, func(n meaning.Node) bool {
		if t, ok := n.(*meaning.Type); ok && t.Package == nil && t.Name != "" {
			_, holds := holders[t.Name]
			found = found || holds || isContainerTypeName(t.Name)
		}
		return !found
	})
	return found
}

// registrationCall matches the methods that register services in dig, fx, do
// and hand-written containers.
var registrationCall = regexp.MustCompile(`^(Must)?(Provide|Register|Singleton|Supply|Override|Decorate|Bind|Package|Lazy|Eager|Transient|As)[A-Za-z]*$`)

// isRegistrationCall reports a call such as c.Provide(newStore). It
// leaves out errors.As, a common call that shares a name with them.
func isRegistrationCall(call *meaning.Call) bool {
	m, ok := call.Callee.(*meaning.Member)
	if !ok || !registrationCall.MatchString(m.Name) {
		return false
	}
	from, _ := treeImported(m)
	return from != "errors"
}

// isFetchCall reports a call that takes services out of a container, such as
// c.Invoke(run) or do.MustInvoke[*Store](i).
func isFetchCall(call *meaning.Call) bool {
	m, ok := call.Callee.(*meaning.Member)
	return ok && (strings.HasPrefix(m.Name, nameInvoke) || strings.HasPrefix(m.Name, "Must"+nameInvoke))
}

// wiringCode tells the functions of one package that register services from the
// rest. A function that is itself handed to a registration call counts too.
type wiringCode struct {
	registered map[string]struct{}
}

func newWiringCode(files []aliasedFile) wiringCode {
	w := wiringCode{registered: map[string]struct{}{}}
	for _, f := range files {
		walkTree(f.file, func(n meaning.Node) {
			call, ok := n.(*meaning.Call)
			if !ok || !isRegistrationCall(call) {
				return
			}
			for _, arg := range call.Args {
				switch v := arg.(type) {
				case *meaning.Name:
					w.registered[v.Text] = struct{}{}
				case *meaning.Member:
					w.registered[v.Name] = struct{}{}
				}
			}
		})
	}
	return w
}

// judge reports whether a declaration registers services, and whether it takes
// any out of a container.
func (w wiringCode) judge(decl meaning.Node) (wires, fetches bool) {
	fn, isFunc := decl.(*meaning.Func)
	if isFunc {
		_, wires = w.registered[fn.Name]
	}
	meaning.Walk(decl, func(n meaning.Node) bool {
		if call, ok := n.(*meaning.Call); ok {
			wires = wires || isFunc && isRegistrationCall(call)
			fetches = fetches || isFetchCall(call)
		}
		return true
	})
	return wires, fetches
}
