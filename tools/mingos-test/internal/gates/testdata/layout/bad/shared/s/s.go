package s

// Breaks: shared/ imports no component, not even a contract.
import "sample.invalid/layout/beta/contract" // want

var Name = contract.Name
