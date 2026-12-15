//go:build windows

package w

// Breaks, on Windows only: shared/ imports no component.
import "sample.invalid/layout/gamma/contract" // want

var Name = contract.Name
