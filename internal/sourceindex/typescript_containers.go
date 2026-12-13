package sourceindex

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// tsContainerWords are the words a TypeScript container binding is named
// by, or ends in, in any case.
var tsContainerWords = []string{"container", "runtime"}

// The lifecycle functions that boot or start a container. A top-level call
// to either also marks an entrypoint.
const (
	tsBootstrap = "bootstrap"
	tsStart     = "start"
)

// tsLifecycleNames are the functions that start or stop a TypeScript
// container besides a creator such as createContainer.
var tsLifecycleNames = map[string]struct{}{
	"init": {}, "initialize": {}, tsBootstrap: {}, "boot": {}, tsStart: {}, "shutdown": {}, "setDefault": {},
}

// tsCreatorPrefixes start the name of a function that builds a container,
// such as createContainer or buildRuntime.
var tsCreatorPrefixes = []string{"create", "build", "make"}

// IsTypeScriptContainerName reports a binding a TypeScript container goes
// by: container or runtime, or a name ending in either, in any case, such as
// appContainer or AppRuntime.
func IsTypeScriptContainerName(name string) bool {
	lower := strings.ToLower(name)
	for _, w := range tsContainerWords {
		if strings.HasSuffix(lower, w) {
			return true
		}
	}
	return false
}

// IsTypeScriptContainerLifecycle reports a function that builds, starts or
// stops a TypeScript container: init, bootstrap, boot, start, shutdown,
// setDefault, or create, build or make followed by a container name, such
// as createContainer.
func IsTypeScriptContainerLifecycle(name string) bool {
	if _, ok := tsLifecycleNames[name]; ok {
		return true
	}
	for _, prefix := range tsCreatorPrefixes {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok || rest == "" {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(rest); unicode.IsUpper(r) && IsTypeScriptContainerName(rest) {
			return true
		}
	}
	return false
}

// hasTSContainerShape reports a TypeScript module singleton: the package
// exports a container-named binding and a lifecycle function.
func hasTSContainerShape(ev PackageEvidence) bool {
	return hasTSContainerBinding(ev) && hasTSContainerLifecycle(ev)
}

func hasTSContainerBinding(ev PackageEvidence) bool {
	for _, names := range [][]string{ev.ExportedDecls, ev.ExportedFuncs} {
		for _, name := range names {
			if IsTypeScriptContainerName(name) {
				return true
			}
		}
	}
	return false
}

func hasTSContainerLifecycle(ev PackageEvidence) bool {
	for _, name := range ev.ExportedFuncs {
		if IsTypeScriptContainerLifecycle(name) {
			return true
		}
	}
	return false
}
