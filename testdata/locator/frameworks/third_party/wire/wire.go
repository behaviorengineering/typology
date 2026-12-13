// Package wire is a local stand-in for github.com/google/wire with the
// names the fixture uses.
package wire

// ProviderSet is a set of providers.
type ProviderSet struct{}

// NewSet creates a provider set.
func NewSet(...interface{}) ProviderSet { return ProviderSet{} }
