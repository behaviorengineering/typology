package sourceindex

// markConfiguredTelemetry labels observability a package that the
// first-party import cap turned away only because it reads config. A
// telemetry package reads its own settings, such as exporter endpoints, so
// its imports of config packages do not count toward the cap. The package
// is classified again without them, and keeps its first role unless that
// gives observability, for certain or in doubt.
func markConfiguredTelemetry(paths []string, nodes []RoleNode, byPath map[string]RoleNode, idx Index, importGraph map[string][]string) {
	keyOf := packageKeys(paths, idx)
	roleOf := make(map[string]string, len(paths))
	for i, p := range paths {
		roleOf[p] = nodes[i].Role
	}
	for i, p := range paths {
		ev := idx.Packages[p]
		if isTelemetryNode(nodes[i]) || !hasObservabilitySignal(ev) {
			continue
		}
		configOut := 0
		for _, imp := range importGraph[p] {
			if k, ok := keyOf[normalizePath(imp)]; ok && k != p && roleOf[k] == RoleConfig {
				configOut++
			}
		}
		if configOut == 0 {
			continue
		}
		node := classifyPackage(ev, countInternalImports(p, importGraph)-configOut)
		if !isTelemetryNode(node) {
			continue
		}
		node.Evidence = append(node.Evidence, "config_imports_uncounted")
		nodes[i] = node
		indexRoleNode(byPath, p, ev, node)
	}
}

// isTelemetryNode reports a package labelled observability, or suspected of it.
func isTelemetryNode(n RoleNode) bool {
	return n.Role == RoleObservability || n.CandidateRole == RoleObservability
}
