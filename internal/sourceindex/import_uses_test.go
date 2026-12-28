package sourceindex

import (
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/meaning"
)

const testRuntimePath = "example.com/app/internal/runtime"

func importUsesOf(t *testing.T, local map[string]string, srcs ...string) map[string]ImportUse {
	t.Helper()
	s := newImportUseShapes()
	reader := meaning.NewGoReader()
	for _, src := range srcs {
		f, err := reader.Read([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		s.trees = append(s.trees, f)
	}
	return s.result(local)
}

func TestImportUseShapes(t *testing.T) {
	t.Parallel()
	local := map[string]string{testRuntimePath: "runtime", "example.com/app/internal/store": "store"}
	cases := []struct {
		name string
		srcs []string
		want map[string]ImportUse
	}{
		{
			name: "call_to_accessor",
			srcs: []string{`package job
import "example.com/app/internal/runtime"
func Run() { runtime.Default().Start() }
`},
			want: map[string]ImportUse{testRuntimePath: {Names: []string{"Default"}}},
		},
		{
			name: "parameter_type_and_fields_read",
			srcs: []string{`package job
import rt "example.com/app/internal/runtime"
func Run(r *rt.Runtime) error { r.Store.Put(); return r.Clock.Err() }
`},
			want: map[string]ImportUse{testRuntimePath: {
				Names:  []string{"Runtime"},
				Types:  []string{"Runtime"},
				Fields: map[string][]string{"Runtime": {"Clock", "Store"}},
			}},
		},
		{
			name: "struct_field_read_in_another_file",
			srcs: []string{
				`package job
import "example.com/app/internal/runtime"
type Worker struct{ rt *runtime.Runtime }
`,
				`package job
func (w *Worker) Do() { w.rt.Queue.Push() }
`,
			},
			want: map[string]ImportUse{testRuntimePath: {
				Names:  []string{"Runtime"},
				Types:  []string{"Runtime"},
				Fields: map[string][]string{"Runtime": {"Queue"}},
			}},
		},
		{
			name: "composite_literal_is_not_a_type_use",
			srcs: []string{`package boot
import "example.com/app/internal/runtime"
func Start() { _ = &runtime.Runtime{} }
`},
			want: map[string]ImportUse{testRuntimePath: {Names: []string{"Runtime"}}},
		},
		{
			name: "local_variable_shadows_import",
			srcs: []string{`package job
import "example.com/app/internal/runtime"
func Run(runtime fake) { runtime.Start() }
type fake struct{}
func (fake) Start() {}
var _ = runtime.Init
`},
			want: map[string]ImportUse{testRuntimePath: {Names: []string{"Init"}}},
		},
		{
			name: "blank_and_dot_imports",
			srcs: []string{`package boot
import (
	_ "example.com/app/internal/runtime"
	. "example.com/app/internal/store"
)
func Start() { Open() }
`},
			want: map[string]ImportUse{
				testRuntimePath:                  {},
				"example.com/app/internal/store": {Dot: true},
			},
		},
		{
			name: "third_party_imports_are_left_out",
			srcs: []string{`package job
import "go.uber.org/dig"
func New() *dig.Container { return dig.New() }
`},
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := importUsesOf(t, local, tc.srcs...)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("import uses\n got %#v\nwant %#v", got, tc.want)
			}
		})
	}
}
