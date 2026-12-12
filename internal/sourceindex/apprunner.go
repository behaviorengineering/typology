package sourceindex

import "strings"

// The exported functions through which main hands a package the whole process.
const (
	funcRun     = "Run"
	funcMain    = "Main"
	funcExecute = "Execute"
)

var appRunFuncs = map[string]struct{}{funcRun: {}, funcMain: {}, funcExecute: {}}

// markAppRunners relabels Go packages that run the process for main. A
// package is an app runner when it would otherwise be adapter or unknown, it
// exports Run, Main or Execute, and every first-party importer outside test
// support is an entrypoint. It becomes an entrypoint, so its imports are
// judged as main's own.
func markAppRunners(paths []string, nodes []RoleNode, byPath map[string]RoleNode, idx Index, importGraph map[string][]string) {
	keyOf := packageKeys(paths, idx)
	roleOf := make(map[string]string, len(paths))
	for i, p := range paths {
		roleOf[p] = nodes[i].Role
	}
	importers := make(map[string][]string, len(paths))
	for _, p := range paths {
		for _, imp := range importGraph[p] {
			k, ok := keyOf[normalizePath(imp)]
			if !ok || k == p {
				continue
			}
			importers[k] = append(importers[k], p)
		}
	}
	for i, p := range paths {
		ev := idx.Packages[p]
		if !isAppRunner(ev, nodes[i].Role, importers[p], roleOf) {
			continue
		}
		node := RoleNode{
			Path: nodes[i].Path, Role: RoleEntrypoint, Confidence: confidenceStage1,
			Evidence: []string{"app_runner", "main_only_importers"}, InspectedStage: 1,
			Modifiers: collectModifiers(ev, RoleEntrypoint), Language: nodes[i].Language,
		}
		nodes[i] = node
		indexRoleNode(byPath, p, ev, node)
	}
}

// isAppRunner reports whether a Go package with the given role and importers
// runs the process for main.
func isAppRunner(ev PackageEvidence, role string, importers []string, roleOf map[string]string) bool {
	if lang := strings.TrimSpace(ev.Language); lang != "" && lang != LangGo {
		return false
	}
	if role != RoleAdapter && role != RoleUnknown {
		return false
	}
	if !exportsRunFunc(ev) {
		return false
	}
	fromMain := false
	for _, q := range importers {
		switch roleOf[q] {
		case RoleEntrypoint:
			fromMain = true
		case RoleTestSupport:
		default:
			return false
		}
	}
	return fromMain
}

func exportsRunFunc(ev PackageEvidence) bool {
	for _, name := range ev.ExportedFuncs {
		if _, ok := appRunFuncs[name]; ok {
			return true
		}
	}
	return false
}
