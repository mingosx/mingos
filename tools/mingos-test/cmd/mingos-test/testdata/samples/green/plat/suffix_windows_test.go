package plat

import "testing"

// TestSuffixWindows is excluded on other systems by the _windows file-name
// suffix alone (no //go:build line).
func TestSuffixWindows(t *testing.T) {}
