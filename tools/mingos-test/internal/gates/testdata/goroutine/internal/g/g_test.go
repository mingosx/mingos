package g

import "testing"

// Allowed: test files are not checked.
func TestG(t *testing.T) { go Work() }
