// Package hidden sits in a directory starting with "_": Go ignores it.
package hidden

import "testing"

func TestInsideUnderscoreDir(t *testing.T) { t.Fatal("must never run") }
