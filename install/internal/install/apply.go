package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
)

// steps are what an install writes, in order (4 to 6 of the package
// documentation), each changing at most one thing on disk — a file written,
// renamed or removed, a directory made — so that stopped after any of them,
// the next run finishes it.
func (s *survey) steps(c Config) []func() error {
	var steps []func() error
	add := func(more ...func() error) { steps = append(steps, more...) }
	record := func(r receipt.Receipt) {
		add(writing(c.Places.Receipt, receipt.Encode(r), 0o644), renaming(c.Places.Receipt))
	}
	var changed []target
	for _, t := range s.targets {
		add(clearing(t.file.Path)...)
		if t.differs() {
			changed = append(changed, t)
		}
	}
	add(clearing(c.Places.Receipt)...)
	var others []string // the directories that can wait until the record names them
	for _, d := range s.dirs {
		if strings.HasPrefix(c.Places.Receipt, d+string(filepath.Separator)) {
			add(making(d))
		} else {
			others = append(others, d)
		}
	}
	record(s.inFlight())
	for _, d := range others {
		add(making(d))
	}
	for _, t := range changed {
		add(writing(t.file.Path, t.data, t.mode))
	}
	for _, t := range changed {
		if t.file.Path == c.Places.Installer.Manifest {
			add(renaming(t.file.Path))
		} else {
			add(replacing(t.file.Path)...)
		}
	}
	record(s.final)
	return steps
}

// inFlight is the record written before any file: what is installed now —
// every file at its path that is the installer's, whichever install put it
// there, and the files this version does not know — and this install in
// flight.
func (s *survey) inFlight() receipt.Receipt {
	r := receipt.Receipt{
		MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion,
		Commit: s.record.Commit, Dirs: s.record.AllDirs(),
		Pending: &receipt.Pending{Commit: s.rel.Commit, Files: files(s.targets), Dirs: s.dirs},
	}
	for _, t := range s.targets {
		if t.now.kind == kindFile {
			r.Files = append(r.Files, receipt.File{Path: t.file.Path, SHA256: t.now.sum})
		}
	}
	r.Files = append(r.Files, s.others...)
	return r
}

// run takes the steps in order and stops at the first that fails. It takes
// nothing back: the record on disk says what the next run has to finish.
func run(steps []func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// clearing removes the fixed-name files an earlier run may have left beside
// target — exactly those names, never a match by prefix — one a step.
func clearing(target string) []func() error {
	var steps []func() error
	for _, p := range layout.Leftovers(target) {
		steps = append(steps, func() error {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return program.IOFailed("removing", p, err)
			}
			return nil
		})
	}
	return steps
}

func making(dir string) func() error {
	return func() error {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return program.IOFailed("making the directory", dir, err)
		}
		return nil
	}
}

// writing puts data into target's temporary file, which must not be there,
// flushed to disk.
func writing(target string, data []byte, mode fs.FileMode) func() error {
	return func() error {
		tmp := layout.TempName(target)
		if err := writeNew(tmp, data, mode); err != nil {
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
