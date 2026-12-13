// Package pumps registers its providers and startup work.
package pumps

import "example.com/registry/registry"

// Install registers the pumps.
func Install() error {
	if err := registry.Provide(newPump); err != nil {
		return err
	}
	return registry.Run(start)
}

type pump struct{}

func newPump() *pump { return &pump{} }

func start(*pump) {}
