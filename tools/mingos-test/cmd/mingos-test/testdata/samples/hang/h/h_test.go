package h

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestHangs starts a grandchild, records both pids for the outer test, then
// never returns.
func TestHangs(t *testing.T) {
	child := exec.Command("/bin/sleep", "300")
	if err := child.Start(); err != nil {
		t.Fatalf("start grandchild: %v", err)
	}
	line := fmt.Sprintf("%d %d\n", os.Getpid(), child.Process.Pid)
	if err := os.WriteFile(pidFile, []byte(line), 0o644); err != nil {
		t.Fatalf("write pid file: %v", err)
	}
	time.Sleep(time.Hour)
}
