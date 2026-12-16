package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	format "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/root/contract"
)

// apply is steps 4 to 7 of an install (see the package documentation).
func (s *survey) apply(c Config) (err error) {
	w := &writes{s: s, receiptPath: c.Places.Receipt}
	defer func() {
		if err != nil {
			err = w.undo(err)
		}
	}()
	for _, p := range append(paths(s.targets), c.Places.Receipt) {
		if err := clearLeftovers(p); err != nil {
			return err
		}
	}
	recordDir := filepath.Dir(c.Places.Receipt)
	if err := w.mkdirs(func(d string) bool { return d == recordDir || isBelow(d, recordDir) }); err != nil {
		return err
	}
	if err := w.record(s.inFlight()); err != nil {
		return err
	}
	if err := w.mkdirs(func(string) bool { return true }); err != nil {
		return err
	}
	for _, t := range s.targets {
		if t.differs() {
			if err := w.temp(t); err != nil {
				return err
			}
		}
	}
	for _, t := range s.targets {
		if t.differs() && t.file.Role != receipt.RoleManifest {
			if err := s.starts(c, t); err != nil {
				return err
			}
		}
	}
	for _, t := range s.targets {
		if t.differs() {
			if err := w.commit(t); err != nil {
				return err
			}
		}
	}
	return w.record(s.final)
}

// inFlight is the record written before any file: what is installed now —
// every file at its path that is the installer's, whichever install put it
// there — and this install in flight. Its source is this install's, so a
// rerun without --from finishes this install.
func (s *survey) inFlight() receipt.Receipt {
	r := receipt.Receipt{
		MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion,
		Source: s.source.Path, Commit: s.record.Commit, Dirs: s.record.AllDirs(),
		Pending: &receipt.Pending{Commit: s.rel.Commit, Files: files(s.targets), Dirs: s.dirs},
	}
	for _, t := range s.targets {
		if t.now.kind == kindFile {
			r.Files = append(r.Files, receipt.File{Role: t.file.Role, Path: t.file.Path, SHA256: t.now.sum})
		}
	}
	return r
}

// writes is what one apply has written so far, so that a failure before
// the first rename takes back exactly that.
type writes struct {
	s           *survey
	receiptPath string
	made        []string // directories made, in order
	temps       []string // temporary files written and not renamed
	recorded    bool     // the record was written
	committed   int      // files renamed into place
}

func (w *writes) mkdirs(which func(string) bool) error {
	for _, d := range w.s.dirs {
		if slices.Contains(w.made, d) || !which(d) {
			continue
		}
		if err := os.Mkdir(d, 0o755); err != nil {
			return program.IOFailed("making the directory", d, err)
		}
		w.made = append(w.made, d)
	}
	return nil
}

func (w *writes) record(r receipt.Receipt) error {
	w.recorded = true
	return writeRecord(w.receiptPath, r)
}

func (w *writes) temp(t target) error {
	tmp := layout.TempName(t.file.Path)
	if err := writeNew(tmp, t.data, t.mode); err != nil {
		return program.IOFailed("writing", tmp, err)
	}
	w.temps = append(w.temps, tmp)
	return nil
}

func (w *writes) commit(t target) error {
	tmp := layout.TempName(t.file.Path)
	if err := replace(tmp, t.file.Path); err != nil {
		return program.IOFailed("renaming into place", t.file.Path, err)
	}
	w.temps = slices.DeleteFunc(w.temps, func(p string) bool { return p == tmp })
	w.committed++
	return nil
}

// undo takes back what was written after failure cause: the temporary
// files always; before the first rename also the record — back to what it
// was, or gone when there was none — and the directories made, while
// empty. After a rename the record keeps the install in flight for the
// next run to finish. A failure of the undo itself is told with cause.
func (w *writes) undo(cause error) error {
	var errs []error
	for _, tmp := range w.temps {
		if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if w.committed == 0 {
		errs = append(errs, w.restoreRecord())
		for _, d := range slices.Backward(w.made) {
			if _, err := removeIfEmpty(d); err != nil {
				errs = append(errs, err)
			}
		}
	}
	err := errors.Join(errs...)
	var e *program.Error
	if err == nil || !errors.As(cause, &e) {
		return errors.Join(cause, err)
	}
	e.Message += "; undoing the install failed too: " + err.Error()
	return e
}

func (w *writes) restoreRecord() error {
	switch {
	case !w.recorded:
		return nil
	case w.s.found:
		return writeRecord(w.receiptPath, w.s.record)
	}
	if err := os.Remove(w.receiptPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// starts runs the program placed in t's temporary file with --version and
// checks it answers as the release's build of that program.
func (s *survey) starts(c Config, t target) error {
	tmp := layout.TempName(t.file.Path)
	out, err := runVersion(tmp, c.Child, VersionLimit, c.Clock.After)
	var aborted *AbortedError
	switch {
	case errors.As(err, &aborted):
		return err
	case err != nil:
		return wontStart(t, "%v", err)
	}
	name, commit, err := identify(t.file.Role, out)
	switch {
	case err != nil:
		return wontStart(t, "its --version printed no identity (%v): %d bytes starting %q", err, len(out), clip(string(out)))
	case name != programName(t.file.Role) || commit != s.rel.Commit:
		return wontStart(t, "its --version names %q at commit %q; the release is %s at commit %s", clip(name), clip(commit), programName(t.file.Role), s.rel.Commit)
	}
	return nil
}

// clip keeps what a program printed short enough for a one-line message.
func clip(s string) string {
	if len(s) <= 80 {
		return s
	}
	return s[:80] + "…"
}

func wontStart(t target, format string, args ...any) error {
	e := program.Fail(program.CodeReleaseWontStart, map[string]string{"program": programName(t.file.Role), "path": layout.TempName(t.file.Path)}, format, args...)
	e.Message = "the new " + programName(t.file.Role) + " does not start right: " + e.Message
	return e
}

// identify reads a --version output: exactly one line holding the
// identity, the root's read through the root's contract.
func identify(role receipt.Role, out []byte) (name, commit string, err error) {
	line, ok := oneLine(out)
	if !ok {
		return "", "", errors.New("not exactly one line")
	}
	if role == receipt.RoleRoot {
		id, err := contract.DecodeIdentity(line)
		return id.Program, id.Commit, err
	}
	id, err := format.DecodeIdentity(line)
	return id.Program, id.Commit, err
}

func oneLine(out []byte) ([]byte, bool) {
	line, rest, _ := bytes.Cut(out, []byte{'\n'})
	return line, len(line) > 0 && len(rest) == 0
}

func programName(role receipt.Role) string {
	if role == receipt.RoleRoot {
		return RootName
	}
	return program.Name
}

// writeNew creates path, which must not be there, with data, flushed to
// disk; on failure path is gone again.
func writeNew(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path) // the file this call made; its content is unknown
	}
	return err
}

// writeRecord replaces the record: its temporary file, flushed, renamed.
func writeRecord(path string, r receipt.Receipt) error {
	tmp := layout.TempName(path)
	if err := writeNew(tmp, receipt.Encode(r), 0o644); err != nil {
		return program.IOFailed("writing", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // not renamed: still this call's
		return program.IOFailed("renaming into place", path, err)
	}
	return nil
}

// clearLeftovers removes the fixed-name files an earlier run may have left
// beside target — exactly those names, never a match by prefix.
func clearLeftovers(target string) error {
	for _, p := range layout.Leftovers(target) {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return program.IOFailed("removing", p, err)
		}
	}
	return nil
}

// dirFate is what removeIfEmpty did with a directory.
//
//mingos:enum
type dirFate int

const (
	dirAbsent  dirFate = iota // not there
	dirRemoved                // empty, removed
	dirLeft                   // something is in it: left
)

// removeIfEmpty removes the directory d when it holds nothing.
func removeIfEmpty(d string) (dirFate, error) {
	entries, err := os.ReadDir(d)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return dirAbsent, nil
	case err != nil:
		return dirAbsent, err
	case len(entries) > 0:
		return dirLeft, nil
	}
	return dirRemoved, os.Remove(d)
}

// isBelow reports whether p lies below dir.
func isBelow(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
