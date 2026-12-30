// Package press only registers what it builds.
package press

import "example.com/mill/yard"

// Install registers the press.
func Install() error { return yard.Container().Provide(newPress) }

func newPress() string { return "press" }
