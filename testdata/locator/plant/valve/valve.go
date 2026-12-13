// Package valve reads the store through the process-wide runtime.
package valve

import "example.com/plant/runtime"

// Count returns the number of readings.
func Count() int { return runtime.Default().Store.Count }
