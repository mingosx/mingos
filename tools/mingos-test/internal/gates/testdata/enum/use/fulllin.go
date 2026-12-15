//go:build linux

package use

import "sample.invalid/enum/e"

// Allowed: every value on Linux.
func Full(c e.Color) int {
	switch c {
	case e.Red, e.Green, e.Blue, e.Violet, e.Gray:
		return 1
	}
	return 0
}
