package sourceindex

import (
	"go/parser"
	"go/token"
	"reflect"
	"testing"
)

func accessorsOf(t *testing.T, srcs ...string) []string {
	t.Helper()
	a := newAccessorShapes()
	fset := token.NewFileSet()
	for i, src := range srcs {
		f, err := parser.ParseFile(fset, "file"+string(rune('a'+i))+".go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		a.add(f)
	}
	return a.result()
}

func TestAccessorShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		srcs []string
		want []string
	}{
		{
			name: "returns_package_var",
			srcs: []string{`package runtime
type Runtime struct{}
var std = &Runtime{}
func Default() *Runtime { return std }
`},
			want: []string{"Default"},
		},
		{
			name: "var_declared_in_another_file",
			srcs: []string{
				`package runtime
var current *Runtime
`,
				`package runtime
type Runtime struct{}
func Current() *Runtime {
	if current == nil {
		return nil
	}
	return current
}
`,
			},
			want: []string{"Current"},
		},
		{
			name: "field_and_atomic_load_of_package_var",
			srcs: []string{`package runtime
import "sync/atomic"
type Runtime struct{ Store any }
var holder atomic.Pointer[Runtime]
var std Runtime
func Load() *Runtime { return holder.Load() }
func Store() any { return std.Store }
`},
			want: []string{"Load", "Store"},
		},
		{
			name: "method_call_on_package_var",
			srcs: []string{`package runtime
type Runtime struct{}
type value[T any] struct{ v *T }
func (s *value[T]) Get() *T { return s.v }
func (s *value[T]) Find(key string) *T { return s.v }
var current value[Runtime]
func Default() *Runtime { return current.Get() }
func Lookup() *Runtime { return current.Find("main") }
`},
			want: []string{"Default"},
		},
		{
			name: "generic_getter_reading_package_container",
			srcs: []string{`package registry
type box struct{}
func (b *box) Invoke(fn any) error { return nil }
var delegate *box
func Get[T any]() T {
	var out T
	_ = delegate.Invoke(func(v T) { out = v })
	return out
}
func Singleton[T any](v T) error { return delegate.Invoke(v) }
func Zero[T any]() T { var out T; return out }
func Run(fn any) bool { return delegate.Invoke(fn) == nil }
`},
			want: []string{"Get"},
		},
		{
			name: "value_after_error_result",
			srcs: []string{`package runtime
type Runtime struct{}
var std *Runtime
func Get() (*Runtime, error) { return std, nil }
`},
			want: []string{"Get"},
		},
		{
			name: "constructors_and_errors_are_not_accessors",
			srcs: []string{`package runtime
import "errors"
type Runtime struct{}
var errClosed = errors.New("closed")
var std *Runtime
func New() *Runtime { r := &Runtime{}; std = r; return r }
func Close() error { return errClosed }
func Shadow() *Runtime { std := &Runtime{}; return std }
func Later() func() *Runtime { return func() *Runtime { return std } }
func lower() *Runtime { return std }
`},
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := accessorsOf(t, tc.srcs...); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("accessors = %v, want %v", got, tc.want)
			}
		})
	}
}
