package install

import (
	"errors"
	"io/fs"
	"os"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/shared/cli"
)

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = false

// runnable: on Windows a file runs by name by its extension, which the
// name looked for already carries (mingos.exe).
func runnable(fs.FileInfo) bool { return true }

// OwnedByOther: Windows has no root.
func OwnedByOther(string) bool { return false }

// A manifest must stay in place until replaced: a stop would lose the selection.
// Windows can only rename a running program. While it is aside and the new
// one not yet in place, the next install can restore it by its manifest.
// The old program goes once unused, here or on a later run (layout.Asides).
func replacing(f file) []func() error {
	target := f.path
	if f.mode&0o111 == 0 {
		return []func() error{renaming(target)}
	}
	var aside string
	return []func() error{
		func() error {
			aside = layout.NextAside(target)
			if err := os.Rename(target, aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return cli.IOFailed("moving aside", target, err)
			}
			return nil
		},
		renaming(target),
		func() error { return tryRemove(aside) }, // it stays while the old program runs, this installer maybe
	}
}
