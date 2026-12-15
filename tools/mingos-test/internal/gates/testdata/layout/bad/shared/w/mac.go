//go:build darwin

package w

// Breaks, on darwin only: shared/ imports no component.
import "sample.invalid/layout/gamma/contract" // want

var Name = contract.Name
