package p

import "testing"

// Allowed: test files are not checked.
func TestP(t *testing.T) { _ = "/home/u/.local/share" + split("x") }
