// Package runtime holds the plant's services and a process-wide instance.
package runtime

import (
	"example.com/plant/bus"
	"example.com/plant/clock"
	"example.com/plant/store"
)

// Runtime holds the plant's services.
type Runtime struct {
	Store *store.Store
	Bus   *bus.Bus
	Clock *clock.Clock
}

var std *Runtime

// Init builds a runtime.
func Init() *Runtime {
	return &Runtime{Store: &store.Store{}, Bus: &bus.Bus{}, Clock: &clock.Clock{}}
}

// SetDefault installs the process-wide runtime.
func SetDefault(r *Runtime) { std = r }

// Default returns the process-wide runtime.
func Default() *Runtime { return std }

// Ready reports whether a runtime is installed.
func Ready() bool { return std != nil }
