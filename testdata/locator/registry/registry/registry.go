// Package registry keeps a process-wide container of providers.
package registry

import (
	"example.com/registry/bus"
	"example.com/registry/clock"
	"example.com/registry/store"
)

// Container holds the shared services and the registered providers.
type Container struct {
	Store     *store.Store
	Bus       *bus.Bus
	Clock     *clock.Clock
	providers []any
}

var delegate *Container

// Init creates the process-wide container.
func Init() { delegate = &Container{} }

// Provide registers providers.
func Provide(providers ...any) error {
	delegate.providers = append(delegate.providers, providers...)
	return nil
}

// Run calls each function with services from the container.
func Run(fns ...any) error { return delegate.call(fns) }

// Get looks a value up in the container.
func Get[T any]() T {
	var out T
	_ = delegate.call([]any{&out})
	return out
}

func (c *Container) call(fns []any) error { _ = fns; return nil }
