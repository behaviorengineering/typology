// Package ledger only passes a dig container along.
package ledger

import "go.uber.org/dig"

// Note describes the container.
func Note(c *dig.Container) string { return describe(c) }

func describe(v any) string { _ = v; return "container" }
