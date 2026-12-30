// Command mill starts the mill.
package main

import (
	"example.com/mill/clock"
	"example.com/mill/press"
	"example.com/mill/scale"
	"example.com/mill/sieve"
	"example.com/mill/yard"
)

func main() {
	_ = press.Install()
	_ = scale.Install()
	_ = sieve.Sift()
	_ = clock.Up()
	_ = yard.Container().Invoke(func(int) {})
}
