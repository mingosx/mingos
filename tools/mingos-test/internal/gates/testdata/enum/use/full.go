//go:build darwin

package use

import "sample.invalid/enum/e"

// Allowed: every value on macOS.
func Full(c e.Color) int {
	switch c {
	case e.Red, e.Green, e.Violet, e.Silver:
		return 1
	case e.Blue:
		return 2
	}
	return 0
}
