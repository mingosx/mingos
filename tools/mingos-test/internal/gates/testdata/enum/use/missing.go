package use

import "sample.invalid/enum/e"

// Breaks: Blue (declared in more.go) is missing; default does not count.
func Missing(c e.Color) int {
	switch c { // want
	case e.Red, e.Green:
		return 1
	default:
		return 0
	}
}
