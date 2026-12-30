package sourceindex

// Go dependency injection frameworks that the assembly graph draws as one
// external container node each.
const (
	FrameworkFx   = "go.uber.org/fx"
	FrameworkDig  = "go.uber.org/dig"
	FrameworkWire = "github.com/google/wire"
)

// Names of dig's container and of the call that takes services out of one.
const (
	digContainerType = "Container"
	nameInvoke       = "Invoke"
)

// frameworkPackageNames maps each framework import path to its package name,
// which is the qualifier a file uses unless it renames the import.
var frameworkPackageNames = map[string]string{
	FrameworkFx:   "fx",
	FrameworkDig:  "dig",
	FrameworkWire: "wire",
}

// withFrameworkNames returns names, the package name of each first-party
// import path, plus each framework a scanned module doesn't already provide.
func withFrameworkNames(names map[string]string) map[string]string {
	out := make(map[string]string, len(names)+len(frameworkPackageNames))
	for path, name := range frameworkPackageNames {
		out[path] = name
	}
	for path, name := range names {
		out[path] = name
	}
	return out
}

// frameworkUses keeps the uses of each framework that isn't a scanned
// package, keyed by its import path.
func frameworkUses(uses map[string]ImportUse, repoPaths map[string]string) map[string]ImportUse {
	var out map[string]ImportUse
	for path := range frameworkPackageNames {
		use, ok := uses[path]
		if !ok {
			continue
		}
		if _, scanned := repoPaths[path]; scanned {
			continue
		}
		if out == nil {
			out = map[string]ImportUse{}
		}
		out[path] = use
	}
	return out
}
