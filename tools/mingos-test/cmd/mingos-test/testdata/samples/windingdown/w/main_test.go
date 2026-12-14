package w

import (
	"os"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

// Every test passes; the package then winds down until the outer test
// releases it, and fails (go test: FAIL).
func TestMain(m *testing.M) {
	testseal.Run(m, testseal.Seal)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(releaseFile); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Exit(1)
}
