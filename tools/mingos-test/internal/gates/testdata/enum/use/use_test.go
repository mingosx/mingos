package use

import (
	"testing"

	"sample.invalid/enum/e"
)

// Allowed: test files are not checked.
func TestUse(t *testing.T) {
	switch e.Red {
	case e.Red:
	}
}
