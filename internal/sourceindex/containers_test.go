package sourceindex

import (
	"go/parser"
	"go/token"
	"reflect"
	"testing"
)

func containerShapesOf(t *testing.T, srcs ...string) (bool, []string) {
	t.Helper()
	c := newContainerShapes()
	fset := token.NewFileSet()
	for i, src := range srcs {
		f, err := parser.ParseFile(fset, "file"+string(rune('a'+i))+".go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		c.add(f)
	}
	holds, bagImports := c.result()
	return holds, firstPartyServiceBags(bagImports, []string{"example.com/app"})
}

func TestContainerShapes_frameworkHolder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		srcs []string
		want bool
	}{
		{
			name: "package_var_initialised",
			srcs: []string{`package container
import "go.uber.org/dig"
var c = dig.New()
func GetContainer() *dig.Container { return c }
`},
			want: true,
		},
		{
			name: "package_var_assigned_in_another_file",
			srcs: []string{
				`package container
import "go.uber.org/dig"
var delegate *dig.Container
`,
				`package container
import "go.uber.org/dig"
func Init() { delegate = dig.New() }
`,
			},
			want: true,
		},
		{
			name: "struct_field_in_literal",
			srcs: []string{`package bus
import do "github.com/samber/do/v2"
type Bus struct{ injector do.Injector }
func New() *Bus { return &Bus{injector: do.New()} }
`},
			want: true,
		},
		{
			name: "struct_field_assigned",
			srcs: []string{`package bus
import "go.uber.org/fx"
type Node struct{ app *fx.App }
func (n *Node) Start() { n.app = fx.New() }
`},
			want: true,
		},
		{
			name: "local_variable_kept_in_struct_literal",
			srcs: []string{`package runtime
import "github.com/samber/do/v2"
type Runtime struct{ injector do.Injector }
func New() *Runtime {
	injector := do.New()
	rt := &Runtime{injector: injector}
	do.ProvideValue(injector, 1)
	return rt
}
`},
			want: true,
		},
		{
			name: "local_variable_kept_in_field",
			srcs: []string{`package runtime
import "go.uber.org/dig"
type Runtime struct{ c *dig.Container }
func (r *Runtime) Init() {
	var c = dig.New()
	r.c = c
}
`},
			want: true,
		},
		{
			name: "local_variable_kept_in_package_var",
			srcs: []string{`package runtime
import "go.uber.org/dig"
var current *dig.Container
func Init() {
	c := dig.New()
	current = c
}
`},
			want: true,
		},
		{
			name: "local_variable_discarded",
			srcs: []string{`package runtime
import "go.uber.org/dig"
var _ = 1
func Init() {
	c := dig.New()
	_ = c
}
`},
			want: false,
		},
		{
			name: "local_variable_only",
			srcs: []string{`package core
import "go.uber.org/fx"
func Build() func() error {
	app := fx.New()
	return app.Err
}
`},
			want: false,
		},
		{
			name: "local_variable_shadows_package_var",
			srcs: []string{`package core
import "go.uber.org/dig"
var c int
func Build() {
	var c *dig.Container
	c = dig.New()
	_ = c
}
`},
			want: false,
		},
		{
			name: "receives_a_container",
			srcs: []string{`package utils
import "go.uber.org/dig"
func Visualise(c *dig.Container) error { return nil }
`},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _ := containerShapesOf(t, tc.srcs...)
			if got != tc.want {
				t.Fatalf("holdsFramework=%v want %v", got, tc.want)
			}
		})
	}
}

func TestContainerShapes_serviceBag(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "runtime_with_three_first_party_packages",
			src: `package runtime
import (
	"example.com/app/internal/a"
	"example.com/app/internal/b"
	"example.com/app/internal/c"
	"net/http"
)
type Runtime struct {
	A *a.Store
	B []b.Queue
	C map[string]c.Mailer
	H *http.Client
}
`,
			want: []string{"Runtime"},
		},
		{
			name: "two_first_party_packages",
			src: `package runtime
import (
	"example.com/app/internal/a"
	"example.com/app/internal/b"
)
type Runtime struct {
	A *a.Store
	B *b.Queue
}
`,
		},
		{
			name: "registry_name_does_not_count",
			src: `package namespace
import (
	"example.com/app/internal/a"
	"example.com/app/internal/b"
	"example.com/app/internal/c"
)
type Registry struct {
	A *a.Store
	B *b.Queue
	C *c.Mailer
}
`,
		},
		{
			name: "third_party_fields_do_not_count",
			src: `package runtime
import (
	"example.com/other/a"
	"example.com/other/b"
	"example.com/other/c"
)
type AppContainer struct {
	A *a.Store
	B *b.Queue
	C *c.Mailer
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, got := containerShapesOf(t, tc.src)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("serviceBags=%v want %v", got, tc.want)
			}
		})
	}
}

// A runtime holding services from many first-party packages, with Init and a
// process default behind SetDefault and Default, stays a container.
func TestLooksLikeContainer_runtimeWithDefaultAccessors(t *testing.T) {
	t.Parallel()
	_, bags := containerShapesOf(t, `package container
import (
	"example.com/app/internal/audit"
	"example.com/app/internal/billing"
	"example.com/app/internal/catalog"
	"example.com/app/internal/jobs"
	"example.com/app/internal/mail"
	"example.com/app/internal/search"
	"example.com/app/internal/store"
	"example.com/app/internal/users"
)
type Runtime struct {
	Audit   *audit.Log
	Billing *billing.Service
	Catalog *catalog.Service
	Jobs    *jobs.Queue
	Mail    mail.Sender
	Search  *search.Index
	Store   *store.DB
	Users   *users.Service
}
`)
	ev := PackageEvidence{
		Language:        LangGo,
		ExportedDecls:   []string{"Runtime"},
		ExportedFuncs:   []string{"Default", "Init", "SetDefault"},
		ServiceBagTypes: bags,
	}
	if !looksLikeContainer(ev, 8) {
		t.Fatalf("runtime with %v is not a container", bags)
	}
	if got := containerEvidence(ev); !reflect.DeepEqual(got, []string{"service_bag"}) {
		t.Fatalf("evidence=%v", got)
	}
}

func TestLooksLikeContainer_goNeedsStructure(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ev   PackageEvidence
		want bool
	}{
		{
			name: "framework_holder",
			ev:   PackageEvidence{Language: LangGo, HoldsDIContainer: true},
			want: true,
		},
		{
			name: "bag_with_named_constructor",
			ev: PackageEvidence{
				Language: LangGo, ServiceBagTypes: []string{"AppRuntime"},
				ExportedFuncs: []string{"NewAppRuntime"},
			},
			want: true,
		},
		{
			name: "bag_without_lifecycle",
			ev:   PackageEvidence{Language: LangGo, ServiceBagTypes: []string{"Runtime"}},
		},
		{
			name: "container_name_alone",
			ev: PackageEvidence{
				Language: LangGo, ExportedDecls: []string{"Runtime"},
				ExportedFuncs: []string{"New"},
			},
		},
		{
			name: "typescript_keeps_the_name_rule",
			ev: PackageEvidence{
				Language: LangTypeScript, ExportedDecls: []string{"AppContainer"},
				ExportedFuncs: []string{"init"},
			},
			want: true,
		},
		{
			name: "typescript_registry_no_longer_counts",
			ev: PackageEvidence{
				Language: LangTypeScript, ExportedDecls: []string{"Registry"},
				ExportedFuncs: []string{"init"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := looksLikeContainer(tc.ev, 3); got != tc.want {
				t.Fatalf("looksLikeContainer=%v want %v", got, tc.want)
			}
		})
	}
}
