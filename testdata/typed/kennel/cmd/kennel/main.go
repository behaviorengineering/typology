// Command kennel opens the kennel.
package main

import "example.com/kennel/yard"

func main() {
	yard.SetDefault(yard.Init())
}
