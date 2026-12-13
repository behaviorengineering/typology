//go:build wireinject

package pump

import "example.com/greenhouse/injector"

// Wire builds the pump from providers.
func Wire() { injector.Build() }
