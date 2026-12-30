// Package dig is a local stand-in for go.uber.org/dig with the names the
// fixture uses, matching the signatures of dig v1.19.0.
package dig

// Container holds providers.
type Container struct{}

// New creates a container.
func New() *Container { return &Container{} }

// Provide registers a constructor.
func (c *Container) Provide(constructor interface{}) error { return nil }

// Invoke runs a function with values from the container.
func (c *Container) Invoke(function interface{}) error { return nil }

// String describes the container.
func (c *Container) String() string { return "container" }
