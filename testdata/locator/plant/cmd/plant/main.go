// Command plant starts the plant.
package main

import "example.com/plant/runtime"

func main() {
	runtime.SetDefault(runtime.Init())
}
