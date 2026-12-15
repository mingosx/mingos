//go:build linux

package w

// Breaks, on linux only: shared/ imports no component.
import "sample.invalid/layout/gamma/contract" // want

var Name = contract.Name
