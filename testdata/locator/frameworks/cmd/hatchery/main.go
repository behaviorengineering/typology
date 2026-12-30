// Command hatchery starts the hatchery with fx.
package main

import (
	"go.uber.org/fx"

	"example.com/hatchery/coop"
	"example.com/hatchery/feeder"
	"example.com/hatchery/hopper"
	"example.com/hatchery/incubator"
	"example.com/hatchery/ledger"
	"example.com/hatchery/nests"
)

func main() {
	_ = coop.Register(nests.NewNest)
	_ = feeder.Feed
	_ = hopper.New
	_ = ledger.Note
	_ = fx.New(fx.Provide(incubator.New), fx.Invoke(incubator.Start))
}
