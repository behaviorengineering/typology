// Package hopper keeps a dig container it didn't create and pulls values out
// of it whenever it needs them.
package hopper

import "go.uber.org/dig"

// Hopper keeps the container.
type Hopper struct{ container *dig.Container }

// New keeps the container it is given.
func New(c *dig.Container) *Hopper { return &Hopper{container: c} }

// Fill asks the container for the feed.
func (h *Hopper) Fill() error { return h.container.Invoke(func(string) {}) }
