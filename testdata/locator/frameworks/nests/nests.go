// Package nests declares its providers as a wire set.
package nests

import "github.com/google/wire"

// Nest holds eggs.
type Nest struct{}

// NewNest builds a nest.
func NewNest() *Nest { return &Nest{} }

// Set provides nests.
var Set = wire.NewSet(NewNest)
