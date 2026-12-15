package contract

// Breaks, in a test file only: a contract imports no internal package.
import (
	"testing"

	"sample.invalid/layout/gamma/internal/g" // want
)

func TestG(t *testing.T) { g.Do() }
