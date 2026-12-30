// Package yard keeps the program's dig container.
package yard

import (
	"time"

	"go.uber.org/dig"
)

var (
	container = dig.New()
	started   = time.Now()
)

// Container hands out the container.
func Container() *dig.Container { return container }

// Started says when the program started.
func Started() time.Time { return started }
