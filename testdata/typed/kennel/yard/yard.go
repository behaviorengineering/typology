// Package yard holds the kennel's services and a process-wide instance.
package yard

import (
	"example.com/kennel/bell"
	"example.com/kennel/feed"
	"example.com/kennel/leash"
)

// Runtime holds the kennel's services.
type Runtime struct {
	Feed  *feed.Feed
	Bell  *bell.Bell
	Leash *leash.Leash
}

var std *Runtime

// Init builds a runtime.
func Init() *Runtime {
	return &Runtime{Feed: &feed.Feed{}, Bell: &bell.Bell{}, Leash: &leash.Leash{}}
}

// SetDefault installs the process-wide runtime.
func SetDefault(r *Runtime) { std = r }

// Default returns the process-wide runtime.
func Default() *Runtime { return std }

// Whistle calls the dogs in.
func (r *Runtime) Whistle() string { return r.Bell.Tone }
