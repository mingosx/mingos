// Package selfmain has a TestMain, but it does not go through the sealing
// module.
package selfmain

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }
