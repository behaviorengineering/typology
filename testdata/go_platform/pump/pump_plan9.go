package pump

import "example.com/greenhouse/valve"

// Drain empties the pump through the valve on Plan 9.
func Drain() { valve.Open() }
