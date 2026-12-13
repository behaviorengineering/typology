// Package feeder receives a dig container it didn't create and pulls
// values out of it.
package feeder

import "go.uber.org/dig"

// Feed asks the container for the feed.
func Feed(c *dig.Container) error { return c.Invoke(func(string) {}) }
