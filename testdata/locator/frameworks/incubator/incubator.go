// Package incubator registers lifecycle hooks and takes its inputs as fx
// parameters.
package incubator

import "go.uber.org/fx"

// Params are the incubator's inputs.
type Params struct {
	fx.In
	Lifecycle fx.Lifecycle
}

// Incubator warms eggs.
type Incubator struct{}

// New builds an incubator and registers its hooks.
func New(p Params) *Incubator {
	p.Lifecycle.Append(fx.Hook{OnStart: func() error { return nil }})
	return &Incubator{}
}

// Start starts the incubator.
func Start(*Incubator) {}
