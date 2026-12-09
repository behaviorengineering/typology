package sourceindex

// ApplyTypeScriptHTTPCall records HTTP route evidence only when the package
// already imported an HTTP library. A bare method name such as get is not enough.
func ApplyTypeScriptHTTPCall(ev *PackageEvidence, callee string) {
	if ev == nil {
		return
	}
	if !ev.ImportsNetHTTP && !ev.ImportsHTTPFramework {
		return
	}
	switch callee {
	case "get", "post", "put", "patch", "delete", "use", "listen", "all":
		ev.HTTPRouteRegister = true
		ev.HTTPFrameworkRoute = true
		ev.HTTPSurfaceIdent = true
	}
}
