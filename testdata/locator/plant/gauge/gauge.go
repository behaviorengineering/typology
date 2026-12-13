// Package gauge takes the whole runtime as a parameter.
package gauge

import "example.com/plant/runtime"

// Label names the topic and zone.
func Label(rt *runtime.Runtime) string { return rt.Bus.Topic + "@" + rt.Clock.Zone }
