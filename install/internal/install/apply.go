package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
)

// steps are what an install writes, in order: what a stopped run left is
// cleared away, the directories are made, every file is written beside its
// place, and only then does the first one take its place. Last, with no file
// to change too, the user's PATH: a run stopped just before it left everything
// else in place.
func (todo *changes) steps(c Config) []func() error {
	steps := clearPathLeftovers(c)
	if len(todo.files) > 0 { // else it is the same release again, which writes nothing in mingos's places
		for _, path := range []string{c.Places.Installer.Path, c.Places.Installer.Manifest, c.Places.Root.Path} {
			for _, p := range leftovers(path) {
				steps = append(steps, func() error { return tryRemove(p) })
			}
		}
	}
	for _, f := range todo.files {
		steps = append(steps, making(filepath.Dir(f.path)))
	}
	for _, f := range todo.files {
		steps = append(steps, writing(f))
	}
	for _, f := range todo.files {
		steps = append(steps, replacing(f.path)...)
	}
	return append(steps, func() error { todo.pathHint = addToPath(c); return nil })
}

// run takes the steps in order and stops at the first that fails.
func run(steps []func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// leftovers are the files earlier runs may have left beside target: its
// temporary file, and old files moved aside.
func leftovers(target string) []string {
	return append([]string{layout.TempName(target)}, layout.Asides(target)...)
}

// tryRemove removes a leftover, if it can. An old program that still runs is in
// no install's way, and a later run tries again; a temporary file that stays
// in the way of a new one is told of when that one is written.
func tryRemove(path string) error {
	_ = os.Remove(path)
	return nil
}

func making(dir string) func() error {
	return func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return program.IOFailed("making the directory", dir, err)
		}
		return nil
	}
}

// writing puts f into its temporary file, which must not be there, flushed
// to disk: half a command in its place would be no mingos any more, and
// neither word would touch it again.
func writing(f file) func() error {
	return func() error {
		tmp := layout.TempName(f.path)
		if err := writeNew(tmp, f.data, f.mode); err != nil {
			return program.IOFailed("writing", tmp, err)
		}
		return nil
	}
}

func writeNew(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// renaming puts target's temporary file in its place, at once.
func renaming(target string) func() error {
	return func() error {
		if err := os.Rename(layout.TempName(target), target); err != nil {
			return program.IOFailed("renaming into place", target, err)
		}
		return nil
	}
}
