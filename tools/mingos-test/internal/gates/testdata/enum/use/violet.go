package use

import "sample.invalid/enum/e"

// Breaks: Violet (declared through the alias Shade) is missing — on every system, whatever else is missing there.
func NoViolet(c e.Color) int {
	switch c { // want
	case e.Red, e.Green, e.Blue:
		return 1
	}
	return 0
}
