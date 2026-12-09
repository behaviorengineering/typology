package sourceindex_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/sourceindex"
)

func TestApplyTypeScriptHTTPCall_requiresHTTPImport(t *testing.T) {
	t.Parallel()
	var ev sourceindex.PackageEvidence
	sourceindex.ApplyTypeScriptHTTPCall(&ev, "get")
	if ev.HTTPRouteRegister || ev.ImportsNetHTTP {
		t.Fatalf("Map.get must not mark HTTP: %+v", ev)
	}
	ev.ImportsHTTPFramework = true
	sourceindex.ApplyTypeScriptHTTPCall(&ev, "get")
	if !ev.HTTPRouteRegister || !ev.HTTPFrameworkRoute {
		t.Fatalf("express app.get should mark HTTP: %+v", ev)
	}
}
