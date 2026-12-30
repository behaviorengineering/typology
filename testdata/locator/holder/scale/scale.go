// Package scale both registers what it builds and looks services up.
package scale

import "example.com/mill/yard"

// Install registers the scale and reads the press.
func Install() error {
	if err := yard.Container().Provide(newScale); err != nil {
		return err
	}
	return yard.Container().Invoke(func(string) {})
}

func newScale() int { return 1 }
