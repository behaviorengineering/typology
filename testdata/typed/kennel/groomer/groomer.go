// Package groomer has two struct fields named Gate of different types, which
// the syntax scan matches by name alone.
package groomer

import "example.com/kennel/yard"

type kennel struct{ Gate *yard.Runtime }

type latch struct{ Open bool }

type pen struct{ Gate *latch }

// Tone reads the bell through the runtime.
func (k kennel) Tone() string { return k.Gate.Bell.Tone }

// Shut reads the latch, which is not the runtime.
func (p pen) Shut() bool { return !p.Gate.Open }
