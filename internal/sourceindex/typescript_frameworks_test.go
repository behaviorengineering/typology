package sourceindex_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

// The kitchen fixture imports @nestjs/core and @nestjs/common, which merge
// into one NestJS record, and declares one @Module with providers and
// imports and one with controllers only.
func TestBuildTypeScript_frameworkUses(t *testing.T) {
	t.Parallel()
	repo := filepath.Join("..", "..", "testdata", "locator", "typescript", "kitchen")
	idx, _, err := sourceindex.BuildTypeScript(repo)
	if err != nil {
		t.Fatal(err)
	}
	pantry := idx.Packages["src/pantry"].FrameworkUses
	want := map[string]sourceindex.ImportUse{sourceindex.FrameworkNestJS: {
		Names:  []string{"Injectable", "ModuleRef"},
		Types:  []string{"ModuleRef"},
		Fields: map[string][]string{"ModuleRef": {"get"}},
	}}
	if !reflect.DeepEqual(pantry, want) {
		t.Errorf("pantry FrameworkUses = %#v, want %#v", pantry, want)
	}
	for path, wiring := range map[string]bool{"src/kitchen": true, "src/tables": false, "src/oven": false} {
		if got := idx.Packages[path].NestModuleWiring; got != wiring {
			t.Errorf("%s NestModuleWiring = %v, want %v", path, got, wiring)
		}
	}
	if got := idx.Packages["src/menu"].FrameworkUses[sourceindex.FrameworkNestJS].Names; !reflect.DeepEqual(got, []string{"Controller", "Get", "NotFoundException"}) {
		t.Errorf("menu NestJS names = %v", got)
	}
}
