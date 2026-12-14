// Package trainer takes the whole runtime, directly and through an embedded
// field the syntax scan can't follow.
package trainer

import "example.com/kennel/yard"

// Call rings the bell and whistles.
func Call(y *yard.Runtime) string { return y.Bell.Tone + y.Whistle() }

type handler struct{ *yard.Runtime }

// Brand names the feed through the embedded runtime.
func (h handler) Brand() string { return h.Feed.Brand }
