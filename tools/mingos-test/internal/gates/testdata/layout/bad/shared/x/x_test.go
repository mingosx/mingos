// Breaks, in an external test package only: shared/ imports no component.
package x_test

import (
	"testing"

	"sample.invalid/layout/gamma/contract" // want
)

func TestX(t *testing.T) { _ = contract.Name }
