package s

import "testing"

func TestRuns(t *testing.T) {}

func TestSkipsItself(t *testing.T) {
	t.Skip("this case skips itself")
}

// TestTableWithSkippedRow passes as a whole while one of its rows skips.
func TestTableWithSkippedRow(t *testing.T) {
	t.Run("runs", func(t *testing.T) {})
	t.Run("skips", func(t *testing.T) { t.Skip("this row skips itself") })
}
