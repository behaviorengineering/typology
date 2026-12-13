package sourceindex

import (
	"reflect"
	"testing"
)

// A package's uses of fx, dig and wire are kept by import path, renamed
// imports included, while a framework that is itself a scanned package stays
// a first-party import.
func TestFrameworkUses(t *testing.T) {
	t.Parallel()
	uses := importUsesOf(t, withFrameworkNames(map[string]string{testRuntimePath: "runtime"}), `package feeder
import (
	godig "go.uber.org/dig"
	"go.uber.org/fx"
	"github.com/google/wire"
	"example.com/app/internal/runtime"
)
type Params struct {
	fx.In
	Rt *runtime.Runtime
}
var Set = wire.NewSet(New)
func New(p Params) {}
func Feed(c *godig.Container) error { return c.Invoke(func() {}) }
`)
	got := frameworkUses(uses, map[string]string{testRuntimePath: "internal/runtime"})
	want := map[string]ImportUse{
		FrameworkDig:  {Names: []string{"Container"}, Types: []string{"Container"}, Fields: map[string][]string{"Container": {"Invoke"}}},
		FrameworkFx:   {Names: []string{"In"}, Types: []string{"In"}},
		FrameworkWire: {Names: []string{"NewSet"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("framework uses = %+v, want %+v", got, want)
	}
	if first := resolveImportUses(uses, map[string]string{testRuntimePath: "internal/runtime"}); len(first) != 1 {
		t.Fatalf("first-party uses = %+v, want only internal/runtime", first)
	}
	scanned := frameworkUses(uses, map[string]string{FrameworkDig: "dig"})
	if _, ok := scanned[FrameworkDig]; ok {
		t.Fatalf("a scanned dig must stay first-party: %+v", scanned)
	}
}
