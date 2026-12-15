//go:build linux

package use

import "sample.invalid/enum/e"

// Breaks on Linux only: Gray exists there and is missing.
func LinMissing(c e.Color) int {
	switch c { // want
	case e.Red, e.Green, e.Blue, e.Violet:
		return 1
	}
	return 0
}
