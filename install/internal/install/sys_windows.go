//go:build windows

package install

import (
	"errors"
	"io/fs"
	"os"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
)

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = false

// runnable: on Windows a file runs by name by its extension, which the
// name looked for already carries (mingos.exe).
func runnable(fs.FileInfo) bool { return true }

// OwnedByOther: Windows has no root.
func OwnedByOther(string) bool { return false }

// replacing puts target's temporary file in its place. Windows cannot replace
// the file of a running program, only rename it, so the old file is first
// moved aside, to a name no other has (layout.NextAside), then the new one
// renamed into place. Between the two target is absent: stopped there, the
// next install puts the file in place. The moved-aside file is removed when
// nothing runs it any more, else by a later run (layout.Asides).
func replacing(target string) []func() error {
	var aside string
	rename := renaming(target)
	return []func() error{
		func() error {
			aside = layout.NextAside(target)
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
		func() error { return tryRemove(aside) }, // it stays while the old program runs, this installer maybe
	}
}
