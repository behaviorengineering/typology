package sourceindex

import (
	"reflect"
	"strings"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

func readGo(t *testing.T, srcs ...string) []*meaning.File {
	t.Helper()
	reader := meaning.NewGoReader()
	files := make([]*meaning.File, 0, len(srcs))
	for _, src := range srcs {
		f, err := reader.Read([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

func TestContainerSigns(t *testing.T) {
	t.Parallel()
	const vars = "package p\n\nimport \"go.uber.org/dig\"\n\nvar c = dig.New()\n\ntype App struct {\n\tin *dig.Container\n}\n\nvar app = &App{in: c}\n"
	const funcs = `package p

func Raw() (any, error) {
	return c, nil
}

func Get[T any]() T {
	var out T
	return out
}

func Default() *App { return app }

func (a *App) Run() { a.in.Invoke(nil) }

func Name() string { return "p" }
`
	got := containerSignsOf(readGo(t, vars, "package p\n\nimport box \"go.uber.org/dig\"\n\nfunc Box() *box.Container { return c }\n", funcs), []string{"Box", "Default", "Get", "Name", "Raw"})
	want := &ContainerSigns{
		Accessors: map[string]string{
			"Box": HandsOutContainer, "Default": HandsOutHolder, "Get": HandsOutService, "Name": HandsOutOther, "Raw": HandsOutOther,
		},
		WireLines: 5, FuncLines: 11,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("signs = %+v, want %+v", got, want)
	}
}

func TestContainerSigns_doubtful(t *testing.T) {
	t.Parallel()
	of := func(kinds ...string) map[string]string {
		out := map[string]string{}
		for _, k := range kinds {
			out[k] = k
		}
		return out
	}
	for name, tc := range map[string]struct {
		signs *ContainerSigns
		want  bool
	}{
		"not read":             {nil, false},
		"small share":          {&ContainerSigns{Accessors: of(HandsOutHolder), WireLines: 19, FuncLines: 100}, true},
		"enough of the code":   {&ContainerSigns{Accessors: of(HandsOutHolder), WireLines: 20, FuncLines: 100}, false},
		"hands out container":  {&ContainerSigns{Accessors: of(HandsOutHolder, HandsOutContainer), WireLines: 1, FuncLines: 100}, false},
		"hands out services":   {&ContainerSigns{Accessors: of(HandsOutHolder, HandsOutService), WireLines: 1, FuncLines: 100}, false},
		"no accessor":          {&ContainerSigns{WireLines: 1, FuncLines: 100}, false},
		"only another value":   {&ContainerSigns{Accessors: of(HandsOutOther), WireLines: 1, FuncLines: 100}, false},
		"holder and something": {&ContainerSigns{Accessors: of(HandsOutHolder, HandsOutOther), WireLines: 1, FuncLines: 100}, true},
	} {
		if got := tc.signs.doubtful(); got != tc.want {
			t.Errorf("%s: doubtful = %v, want %v", name, got, tc.want)
		}
	}
}

func TestSettleContainer_doubt(t *testing.T) {
	t.Parallel()
	ev := PackageEvidence{
		Path: "internal/yard", Language: LangGo, HoldsDIContainer: true,
		ContainerSigns: &ContainerSigns{Accessors: map[string]string{"Default": HandsOutHolder}, WireLines: 1, FuncLines: 100},
	}
	node := classifyPackage(ev, 0)
	if node.Role != RoleUnknown || node.CandidateRole != RoleContainer || strings.Join(node.Evidence, " ") != "di_framework_holder container_lines:1/100" {
		t.Errorf("node = %+v, want an unknown that may be a container", node)
	}
	ev.ContainerSigns.WireLines = 50
	if node = classifyPackage(ev, 0); node.Role != RoleContainer || node.CandidateRole != "" {
		t.Errorf("node = %+v, want a container", node)
	}
}

func TestImportUseShapes_wiring(t *testing.T) {
	t.Parallel()
	const head = "package job\n\nimport (\n\t\"errors\"\n\n\trt \"example.com/app/internal/runtime\"\n\t\"go.uber.org/dig\"\n)\n\nvar _ = errors.New\n\n"
	for name, tc := range map[string]struct {
		src    string
		wires  []string
		stored bool
	}{
		"registers":                  {src: "func Install() { rt.Get().Provide(newJob) }", wires: []string{"Get"}},
		"registers and fetches":      {src: "func Install() { rt.Get().Provide(newJob); rt.Get().Invoke(run) }"},
		"registered constructor":     {src: "func Install(c box) { c.Provide(newJob) }\n\nfunc newJob() any { return rt.Get() }", wires: []string{"Get"}},
		"also used elsewhere":        {src: "func Install() { rt.Get().Provide(newJob) }\n\nfunc Run() { rt.Get().Start() }"},
		"matches an error":           {src: "func Run(err error) { rt.Get().Start(errors.As(err, nil)) }"},
		"container in a field":       {src: "type Job struct{ c *dig.Container }\n\nfunc (j *Job) Run() { j.c.Invoke(run) }", stored: true},
		"container in a variable":    {src: "var c *dig.Container\n\nfunc Run() { c.Invoke(run) }", stored: true},
		"container as a parameter":   {src: "func Run(c *dig.Container) { c.Invoke(run) }"},
		"field while registering":    {src: "type Job struct{ c *dig.Container }\n\nfunc (j *Job) Run() { j.c.Provide(newJob); j.c.Invoke(run) }"},
		"field of another container": {src: "type Job struct{ c *rt.Container }\n\nfunc (j *Job) Run() { j.c.Invoke(run) }"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			uses := importUsesOf(t, map[string]string{testRuntimePath: "runtime", FrameworkDig: "dig"}, head+tc.src+"\n")
			if got := uses[testRuntimePath].WiresOnly; !reflect.DeepEqual(got, tc.wires) {
				t.Errorf("wires only = %v, want %v", got, tc.wires)
			}
			if got := uses[FrameworkDig].StoredFetch; got != tc.stored {
				t.Errorf("stored fetch = %v, want %v", got, tc.stored)
			}
		})
	}
}
