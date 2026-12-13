// Package shed takes the runtime but does not type-check.
package shed

import "example.com/kennel/yard"

// Peek adds a number to a string.
func Peek(y *yard.Runtime) string { return y.Feed.Brand + 1 }
