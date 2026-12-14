package twin

import "testing"

// TestGamma shares its name with tier-3 tier3.TestGamma but carries no
// directive: it is tier 1 and must run by default.
func TestGamma(t *testing.T) {}
