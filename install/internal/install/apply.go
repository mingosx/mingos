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
// place, and only then does the first one take its place.
func (todo changes) steps(c Config) []func() error {
	var steps []func() error
	for _, path := range []string{c.Places.Installer.Path, c.Places.Installer.Manifest, c.Places.Root.Path} {
		steps = append(steps, clearing(path, removeTemp, tryRemove)...)
	}
	for _, f := range todo {
		steps = append(steps, making(filepath.Dir(f.path)))
	}
	for _, f := range todo {
		steps = append(steps, writing(f))
	}
	for _, f := range todo {
		steps = append(steps, replacing(f.path)...)
	}
	return steps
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

// clearing takes away what earlier runs may have left beside target, one file
// a step: its temporary file by temp, every old file moved aside by aside.
func clearing(target string, temp, aside func(path string) error) []func() error {
	steps := []func() error{func() error { return temp(layout.TempName(target)) }}
	asides, err := layout.Asides(target)
	if err != nil {
		return append(steps, func() error { return program.IOFailed("listing", filepath.Dir(target), err) })
	}
	for _, p := range asides {
		steps = append(steps, func() error { return aside(p) })
	}
	return steps
}

// removeTemp removes a temporary file, whose name the install needs.
func removeTemp(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return program.IOFailed("removing", path, err)
	}
	return nil
}

// tryRemove removes an old file moved aside. One that stays is in no
// install's way — its program still runs, mostly — and a later run tries again.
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
