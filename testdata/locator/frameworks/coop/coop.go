// Package coop keeps the process-wide dig container it creates.
package coop

import "go.uber.org/dig"

var container = dig.New()

// Register adds a constructor to the coop.
func Register(constructor interface{}) error { return container.Provide(constructor) }
