//go:build plan9

package porch

import "example.com/kennel/yard"

// Length reads the leash.
func Length(y *yard.Runtime) int { return y.Leash.Length }
