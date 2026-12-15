//go:build windows

package use

import "sample.invalid/enum/e"

// Breaks on Windows only: Black exists there and is missing.
func WinMissing(c e.Color) int {
	switch c { // want
	case e.Red, e.Green, e.Blue, e.Violet:
		return 1
	}
	return 0
}
