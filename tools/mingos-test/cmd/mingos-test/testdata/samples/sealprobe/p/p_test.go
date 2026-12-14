package p

import (
	"os"
	"strings"
	"testing"
)

// TestEnvSealed passes only when the test process cannot see the entry's
// home directory, the extra variable given to the entry, or the host's TZ.
func TestEnvSealed(t *testing.T) {
	home := os.Getenv("HOME")
	if home == "" {
		t.Errorf("HOME is empty; want a sandbox home")
	}
	if home == fakeHome || strings.HasPrefix(home, fakeHome+string(os.PathSeparator)) {
		t.Errorf("HOME = %q is the entry's own home %q; want a sandbox", home, fakeHome)
	}
	if v, ok := os.LookupEnv(leakName); ok {
		t.Errorf("%s is visible in the test process (%q); want only whitelisted variables", leakName, v)
	}
	for _, kv := range os.Environ() {
		if strings.Contains(kv, leakValue) {
			t.Errorf("environment entry %q carries the leaked value", kv)
		}
	}
	if os.Getenv("TZ") == hostTZ {
		t.Errorf("TZ = %q came through from the host; want it pinned", hostTZ)
	}
}

// TestSentinelFails always fails, so the outer test can tell that this
// package's outcomes were really observed.
func TestSentinelFails(t *testing.T) {
	t.Fatal("sentinel: always fails")
}
