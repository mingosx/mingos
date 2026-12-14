package f

import "testing"

func TestPasses(t *testing.T) {}

func TestBroken(t *testing.T) {
	t.Fatal("deliberately broken assertion")
}
