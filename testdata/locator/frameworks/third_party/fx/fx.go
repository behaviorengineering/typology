// Package fx is a local stand-in for go.uber.org/fx with the names the
// fixture uses, matching the signatures of fx v1.24.0.
package fx

// Option configures an App.
type Option interface{ apply() }

type option struct{}

func (option) apply() {}

// App is an application.
type App struct{}

// In marks a parameter struct.
type In struct{}

// Out marks a result struct.
type Out struct{}

// Hook is a pair of start and stop callbacks.
type Hook struct{ OnStart, OnStop func() error }

// Lifecycle registers hooks.
type Lifecycle interface{ Append(Hook) }

// New builds an App.
func New(opts ...Option) *App { return &App{} }

// Provide registers constructors.
func Provide(constructors ...interface{}) Option { return option{} }

// Invoke registers functions to run on start.
func Invoke(funcs ...interface{}) Option { return option{} }
