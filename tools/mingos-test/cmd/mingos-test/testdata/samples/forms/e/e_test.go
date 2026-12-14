package e

import (
	"fmt"
	"testing"
)

func TestPlain(t *testing.T) {}

// Example_ok's output matches: go test reports it as passing.
func Example_ok() {
	fmt.Println("ok")
	// Output: ok
}

// Example_wrong's output does not match: go test reports it as failing.
func Example_wrong() {
	fmt.Println("actual")
	// Output: expected
}

// Example_noOutput has no output comment: go test compiles it but never
// runs it, so it is not a test that can have an outcome.
func Example_noOutput() {
	fmt.Println("not checked")
}

// FuzzSeed runs its seed corpus under plain go test; the seed fails.
func FuzzSeed(f *testing.F) {
	f.Add("boom")
	f.Fuzz(func(t *testing.T, s string) {
		if s == "boom" {
			t.Fatal("seed input fails")
		}
	})
}
