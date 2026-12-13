//go:build plan9 && arm64

package pump

import "example.com/greenhouse/sensor"

// Flush clears the line after a sensor reading.
func Flush() { sensor.Read() }
