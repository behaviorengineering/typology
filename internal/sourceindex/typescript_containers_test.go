package sourceindex_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestIsTypeScriptContainerName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"container": true, "runtime": true, "appContainer": true, "AppRuntime": true,
		"APP_CONTAINER": true, "containers": false, "runner": false, "Store": false,
	} {
		if got := sourceindex.IsTypeScriptContainerName(name); got != want {
			t.Errorf("IsTypeScriptContainerName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestIsTypeScriptContainerLifecycle(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"init": true, "bootstrap": true, "createContainer": true, "buildAppRuntime": true,
		"createLogger": false, "create": false, "creatorContainer": false, "getContainer": false,
	} {
		if got := sourceindex.IsTypeScriptContainerLifecycle(name); got != want {
			t.Errorf("IsTypeScriptContainerLifecycle(%q) = %v, want %v", name, got, want)
		}
	}
}
