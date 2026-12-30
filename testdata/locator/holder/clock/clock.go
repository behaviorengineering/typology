// Package clock reads a value that is not the container.
package clock

import (
	"time"

	"example.com/mill/yard"
)

// Up says how long the program has run.
func Up() time.Duration { return time.Since(yard.Started()) }
