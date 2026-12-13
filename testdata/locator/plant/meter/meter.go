// Package meter builds its own runtime and reads the process-wide one.
package meter

import "example.com/plant/runtime"

// Same reports whether a fresh runtime matches the installed one.
func Same() bool { return runtime.Init() == runtime.Default() }
