package d

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHomeSealedDirect passes only when, run directly with go test (no
// entry), HOME has been rewritten to something that cannot be created.
func TestHomeSealedDirect(t *testing.T) {
	home := os.Getenv("HOME")
	if home == "" || home == fakeHome || strings.HasPrefix(home, fakeHome+string(os.PathSeparator)) {
		t.Fatalf("HOME = %q; want it rewritten away from %q", home, fakeHome)
	}
	probe := filepath.Join(home, "probe")
	if err := os.MkdirAll(probe, 0o755); err == nil {
		t.Errorf("MkdirAll(%q) succeeded; the sealed HOME must be impossible to create", probe)
	}
}
