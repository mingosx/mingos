package mingos

import "testing"

// A deliberately failing test: a pull request carrying it must not merge.
func TestGateProbeMustNotMerge(t *testing.T) { t.Fatal("gate probe: this pull request must not merge") }
