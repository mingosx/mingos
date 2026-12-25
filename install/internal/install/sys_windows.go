//go:build windows

package install

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/mingosx/mingos/install/internal/layout"
)

// rootWaits says whether the root that forwarded a word waits for the
// program it forwarded to: on Windows it runs it as a child and waits,
// holding its own file open.
const rootWaits = true

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = false

// runnable: on Windows a file runs by name by its extension, which the
// name looked for already carries (mingos.exe).
func runnable(fs.FileInfo) bool { return true }

// replace puts tmp at target. Windows cannot replace the file of a running
// program, only rename it, so the old file is first moved aside
// (layout.AsideName), then tmp renamed into place. Between the two renames
// target is absent: interrupted there, the record still holds the install
// in flight and the next run puts the file in place. The moved-aside file
// is removed when nothing runs it any more, else by a later run
// (layout.Leftovers).
func replace(tmp, target string) error {
	aside := layout.AsideName(target)
	if err := os.Rename(target, aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Rename(aside, target) // the old file back where it was; the error to report is the one above
		return err
	}
	_ = os.Remove(aside) // fails while the old program runs; a later run clears it
	return nil
}

// isolate: nothing to do; killTree ends the process alone, not what it
// started (Windows has no process group to end at once without a job
// object; --version starts nothing).
func isolate(*exec.Cmd) {}

func killTree(cmd *exec.Cmd) { _ = cmd.Process.Kill() } // a process already gone has nothing left to end

// Quote spells p for cmd.exe and PowerShell: in double quotes when it holds
// a space or a character either reads specially. A Windows path holds no
// double quote.
func Quote(p string) string {
	if p != "" && !strings.ContainsAny(p, " \t&()[]{}^=;!'+,`~$@%") {
		return p
	}
	return `"` + p + `"`
}
