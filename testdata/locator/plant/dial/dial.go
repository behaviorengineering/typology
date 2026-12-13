// Package dial only checks whether a runtime is installed.
package dial

import "example.com/plant/runtime"

// Up reports whether the plant is up.
func Up() bool { return runtime.Ready() }
