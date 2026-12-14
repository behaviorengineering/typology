// Package porch takes the runtime, and has a file only plan9 builds.
package porch

import "example.com/kennel/yard"

// Tone reads the bell.
func Tone(y *yard.Runtime) string { return y.Bell.Tone }
