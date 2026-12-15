package use

import "sample.invalid/enum/e"

// Breaks: a switch through the alias Shade is a switch on Color.
func Alias(s e.Shade) int {
	switch s { // want
	case e.Red, e.Green:
		return 1
	}
	return 0
}
