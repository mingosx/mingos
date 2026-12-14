package a

import "testing"

// No tier directive: the entry must treat it as tier 1.
func TestAlpha(t *testing.T) {
	if Add(1, 2) != 3 {
		t.Fatal("Add(1, 2) != 3")
	}
}

// TestBeta declares tier 2.
//
//mingos:tier 2
func TestBeta(t *testing.T) {
	if Add(2, 2) != 4 {
		t.Fatal("Add(2, 2) != 4")
	}
}

// TestWithSubtests is one top-level test with two subtests.
func TestWithSubtests(t *testing.T) {
	t.Run("one", func(t *testing.T) {})
	t.Run("two", func(t *testing.T) {})
}
