package stuck

import (
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

// Every test passes, then the package hangs while winding down.
func TestMain(m *testing.M) {
	testseal.Run(m, testseal.Seal)
	time.Sleep(time.Hour)
}
