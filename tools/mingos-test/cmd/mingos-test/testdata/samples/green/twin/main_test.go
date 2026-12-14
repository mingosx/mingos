package twin

import (
	"os"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

// This package goes through the sealing module via Run rather than Main.
func TestMain(m *testing.M) { os.Exit(testseal.Run(m, testseal.Seal)) }
