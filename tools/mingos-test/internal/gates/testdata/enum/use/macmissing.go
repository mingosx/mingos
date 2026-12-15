//go:build darwin

package use

import "sample.invalid/enum/e"

// Breaks on macOS only: Silver exists there and is missing.
func MacMissing(c e.Color) int {
	switch c { // want
	case e.Red, e.Green, e.Blue, e.Violet:
		return 1
	}
	return 0
}
