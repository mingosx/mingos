package s

import "testing"

func TestRuns(t *testing.T) {}

func TestSkipsItself(t *testing.T) {
	t.Skip("this case skips itself")
}
