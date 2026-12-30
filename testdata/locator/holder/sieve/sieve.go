// Package sieve looks its services up when it needs them.
package sieve

import "example.com/mill/yard"

// Sift asks the container for the press.
func Sift() error { return yard.Container().Invoke(func(string) {}) }
