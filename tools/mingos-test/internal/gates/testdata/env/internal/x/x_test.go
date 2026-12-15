package x

import (
	"os"
	"testing"
)

// Allowed: test files are not checked.
func TestX(t *testing.T) { _ = os.Getenv("A") }
