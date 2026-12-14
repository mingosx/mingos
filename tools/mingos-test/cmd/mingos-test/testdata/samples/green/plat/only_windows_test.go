//go:build windows

package plat

import "testing"

// TestOnlyOnWindows is excluded on every other system by the file's tag.
func TestOnlyOnWindows(t *testing.T) {}
