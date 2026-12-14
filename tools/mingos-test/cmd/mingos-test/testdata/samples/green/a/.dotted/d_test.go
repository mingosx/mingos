// Package dotted sits in a directory starting with ".": Go ignores it.
package dotted

import "testing"

func TestInsideDotDir(t *testing.T) { t.Fatal("must never run") }
