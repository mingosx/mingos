package a

import "testing"

// TestFirst is all the first run has; the outer test adds later_test.go
// (importing standard packages nothing has compiled yet) before the second.
func TestFirst(t *testing.T) {}
