// Package filters registers a provider and later looks services up.
package filters

import "example.com/registry/registry"

// Install registers the filters.
func Install() error { return registry.Provide(newFilter) }

// Active returns the registered filters.
func Active() []string { return registry.Get[[]string]() }

func newFilter() []string { return nil }
