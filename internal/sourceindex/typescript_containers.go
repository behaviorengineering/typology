package sourceindex

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// containerWords are the words a TypeScript or Python container binding is
// named by, or ends in, in any case.
var containerWords = []string{"container", "runtime"}

// The lifecycle functions that boot or start a container, in TypeScript and
// Python. A top-level TypeScript call to bootstrap or start also marks an
// entrypoint.
const (
	lifecycleBootstrap = "bootstrap"
	lifecycleStart     = "start"
	lifecycleBoot      = "boot"
)

// containerLifecycleNames are the functions that start or stop a
// container in both TypeScript and Python.
var containerLifecycleNames = []string{
	"init", "initialize", lifecycleBootstrap, lifecycleBoot, lifecycleStart, "shutdown",
}

// lifecycleSet returns the shared lifecycle names and the given extra ones.
func lifecycleSet(extra ...string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, names := range [][]string{containerLifecycleNames, extra} {
		for _, n := range names {
			out[n] = struct{}{}
		}
	}
	return out
}

// tsLifecycleNames are the functions that start or stop a TypeScript
// container besides a creator such as createContainer.
var tsLifecycleNames = lifecycleSet("setDefault")

// tsCreatorPrefixes start the name of a function that builds a container,
// such as createContainer or buildRuntime.
var tsCreatorPrefixes = []string{"create", "build", "make"}

// IsTypeScriptContainerName reports a binding a TypeScript container goes
// by: container or runtime, or a name ending in either, in any case, such as
// appContainer or AppRuntime.
func IsTypeScriptContainerName(name string) bool {
	lower := strings.ToLower(name)
	for _, w := range containerWords {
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
