package tier3

import "testing"

// TestGamma declares tier 3: out of scope by default.
//
//mingos:tier 3
func TestGamma(t *testing.T) {}

// TestGammaExtra has TestGamma as a name prefix; naming TestGamma must not
// select it.
//
//mingos:tier 3
func TestGammaExtra(t *testing.T) {}
