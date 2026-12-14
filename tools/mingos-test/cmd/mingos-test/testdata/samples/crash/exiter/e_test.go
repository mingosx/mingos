package exiter

import (
	"os"
	"testing"
)

// TestExits ends the test process mid-test: go test -json shows a run
// event for it and no terminal event, and the package fails.
func TestExits(t *testing.T) { os.Exit(3) }
