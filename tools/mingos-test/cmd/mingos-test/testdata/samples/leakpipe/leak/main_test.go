package leak

import (
	"fmt"
	"os"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

// Every test passes, then the package's own after-run check fails.
func TestMain(m *testing.M) {
	testseal.Run(m, testseal.Seal)
	fmt.Println("leak check: 1 goroutine still running")
	os.Exit(1)
}
