//go:build windows

package use

import "sample.invalid/enum/e"

// Allowed: every value on Windows.
func Full(c e.Color) int {
	switch c {
	case e.Red, e.Green, e.Blue, e.Violet, e.Black:
		return 1
	}
	return 0
}
