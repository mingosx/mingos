package f

import (
	"os"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

// Its one test fails; the package then stays open until the outer test
// releases it (one minute at most), so go has reported the failure while
// the package has not ended yet.
func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(releaseFile); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Exit(code)
}
