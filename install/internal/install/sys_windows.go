//go:build windows

package install

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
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

// replacing puts the temporary file of the program at target in its place.
// Windows cannot replace the file of a running program, only rename it, so
// the old file is first moved aside (layout.AsideName), then the new one
// renamed into place. Between the two target is absent: stopped there, the
// record still holds the install in flight and the next run puts the file in
// place. The moved-aside file is removed when nothing runs it any more, else
// by a later run (layout.Leftovers).
func replacing(target string) []func() error {
	aside, rename := layout.AsideName(target), renaming(target)
	return []func() error{
		func() error {
			if err := os.Rename(target, aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return program.IOFailed("moving aside", target, err)
			}
			return nil
		},
		func() error {
			err := rename()
			if err != nil {
				_ = os.Rename(aside, target) // the old file back where it was; the error to report is the one above
			}
			return err
		},
		func() error {
			_ = os.Remove(aside) // fails while the old program runs, this installer maybe
			return nil
		},
	}
}

// Quote spells p for cmd.exe and PowerShell: in double quotes when it holds
// a space or a character either reads specially. A Windows path holds no
// double quote.
func Quote(p string) string {
	if p != "" && !strings.ContainsAny(p, " \t&()[]{}^=;!'+,`~$@%") {
		return p
	}
	return `"` + p + `"`
}
