package f

import "testing"

func TestFailsAtOnce(t *testing.T) {
	t.Fatal("deliberately broken assertion")
}
