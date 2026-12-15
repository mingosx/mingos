package use

import "sample.invalid/enum/e"

// Allowed: Plain is not marked.
func Plain(p e.Plain) int {
	switch p {
	case e.P1:
		return 1
	}
	return 0
}
