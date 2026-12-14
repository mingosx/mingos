// Package inner lives under testdata/: Go never builds or tests it, so the
// entry must not list it anywhere.
package inner

import "testing"

func TestInsideTestdata(t *testing.T) { t.Fatal("must never run") }
