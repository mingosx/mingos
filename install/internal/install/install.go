// Package install puts a release's programs where they run and registers
// their words with the root, and takes them away again. Everything it does
// to a home goes through the install record (package receipt) and one side
// lock (package lock).
//
// An install is given a release already in memory, judged and tried
// (package release), and is one unit, in this order, every step inside the
// lock:
//
//  1. read the record;
//  2. look at every path it is to take: one holding what neither the
//     record's installed files nor its install in flight put there is
//     refused, and so is another manifest claiming one of its words;
//  3. when the record and every file already are what this install would
//     leave, stop: already installed, nothing touched;
//  4. clear its fixed-name temporary files, make the record's directory,
//     and write the record with the install in flight: every path to take
//     with the fingerprint it will hold, every directory to make;
//  5. make the other directories and put every file that differs into a
//     temporary file beside its target, flushed to disk;
//  6. put the temporary files in place one at a time, in the order of the
//     table of the programs (package layout), each program's manifest after
//     it, and last write the record with the install done.
//
// What an install and an uninstall write is a list of steps, each changing
// at most one thing on disk. A step that fails ends the run there, as a kill
// would: nothing is taken back, and the next run finishes it. The record
// holds the install in flight until the last step, and a path that holds a
// fingerprint of the record is the installer's own.
//
// It guards against a killed process, not against a power cut: files are
// flushed before they are renamed, directories are not flushed.
//
// Known gaps, by ruling: a first install stopped after making the record's
// directory and before the record lands leaves directories no record names.
// An uninstall then clears the record's temporary file, if there, says it is
// done and leaves the directories, empty. An uninstall stopped after
// removing the record and before the directories leaves them empty too; a
// rerun says it is done.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
)

// LockWait bounds the wait for another install or uninstall to let go of
// the lock.
const LockWait = time.Minute

// Config is what the entry read and the command decided, handed down.
type Config struct {
	Places   layout.Places
	PathList string // PATH, to say whether the root is found by name
	Program  string // this process's own file
}

// Outcome is how an install or uninstall ended.
type Outcome string

const (
	Installed          Outcome = "installed"
	AlreadyInstalled   Outcome = "already_installed"
	Uninstalled        Outcome = "uninstalled"
	AlreadyUninstalled Outcome = "already_uninstalled"
)

// Result is what an install did.
type Result struct {
	Outcome         Outcome       `json:"outcome"`
	InstalledCommit string        `json:"installed_commit"` // the commit of the release now in place
	OnPath          bool          `json:"on_path"`          // a PATH entry is the root's directory
	PathHint        string        `json:"path_hint"`        // what to do when OnPath is false; "" otherwise
	ShadowedBy      string        `json:"shadowed_by"`      // a mingos that PATH finds first; "" when none
	Places          layout.Places `json:"places"`
}

// Install puts rel, a release already judged and tried, in place.
func Install(c Config, rel release.Release) (Result, error) {
	r := Result{Outcome: AlreadyInstalled, InstalledCommit: rel.Commit, Places: c.Places}
	err := locked(c, func(*lock.Lock) error {
		s, err := look(c, rel)
		if err != nil || s.done() {
			return err
		}
		r.Outcome = Installed
		return run(s.steps(c))
	})
	if err != nil {
		return Result{}, err
	}
	r.OnPath, r.ShadowedBy = lookPath(c.PathList, c.Places.Root.Path)
	if !r.OnPath {
		r.PathHint = filepath.Dir(c.Places.Root.Path) + " is not on PATH: add it to PATH to run " + c.Places.Root.Name + " by name; the installer changes no shell start-up file"
	}
	return r, nil
}

// locked takes the lock, has work done and lets go of the lock.
func locked(c Config, work func(*lock.Lock) error) error {
	l, err := lock.Acquire(c.Places.Lock, LockWait)
	switch {
	case errors.Is(err, lock.ErrBusy):
		return program.CodeBusy.Fail(map[string]string{"lock": c.Places.Lock, "wait": LockWait.String()},
			"another install or uninstall held %s for %s", c.Places.Lock, LockWait)
	case err != nil:
		return program.IOFailed("locking", c.Places.Lock, err)
	}
	defer l.Release()
	return work(l)
}

// survey is what an install found, before it writes anything.
type survey struct {
	record  receipt.Receipt
	rel     release.Release
	targets []target       // in the order they are put in place
	others  []receipt.File // files of the record this version does not know: left alone and kept on it
	dirs    []string       // directories to make, each before those below it
	final   receipt.Receipt
}

// target is one file to put in place.
type target struct {
	file receipt.File // its path and the fingerprint it will hold
	data []byte
	mode fs.FileMode
	put  []func() error // the steps that take its temporary file into place
	now  state          // what is at the path now
}

func (t target) differs() bool { return t.now.sum != t.file.SHA256 }

// look is steps 1 to 3: everything an install reads and judges.
func look(c Config, rel release.Release) (*survey, error) {
	s := &survey{rel: rel}
	var err error
	if s.record, _, err = c.record(); err != nil {
		return nil, err
	}
	for _, p := range c.Places.Programs() {
		s.targets = append(s.targets, newTarget(p.Path, s.rel.Files[p.Name].Data, 0o755, replacing(p.Path)))
		if p.Manifest != "" {
			s.targets = append(s.targets, newTarget(p.Manifest, manifest(p), 0o644, []func() error{renaming(p.Manifest)}))
		}
	}
	for _, p := range append(paths(s.targets), c.Places.Receipt) {
		made, err := absentDirs(filepath.Dir(p))
		if err != nil {
			return nil, err
		}
		s.dirs = union(s.dirs, made)
	}
	owned := s.record.Owned()
	for i := range s.targets {
		t := &s.targets[i]
		if t.now, err = stateOf(t.file.Path); err != nil {
			return nil, err
		}
		if t.now.kind != kindAbsent && !(t.now.kind == kindFile && owned[t.file.Path][t.now.sum]) {
			return nil, program.CodeTargetNotOurs.Fail(map[string]string{"path": t.file.Path, "kind": string(t.now.kind)},
				"%s holds a %s the installer did not put there", t.file.Path, t.now.kind)
		}
	}
	for _, p := range c.Places.Programs() {
		if err := wordsFree(p, paths(s.targets)); err != nil {
			return nil, err
		}
	}
	for _, f := range s.record.AllFiles() {
		if !slices.Contains(paths(s.targets), f.Path) && !slices.Contains(s.others, f) {
			s.others = append(s.others, f)
		}
	}
	s.final = receipt.Receipt{
		MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion,
		Commit: s.rel.Commit, Files: append(files(s.targets), s.others...),
		Dirs: union(s.record.AllDirs(), s.dirs),
	}
	return s, nil
}

func newTarget(path string, data []byte, mode fs.FileMode, put []func() error) target {
	return target{file: receipt.File{Path: path, SHA256: sum(data)}, data: data, mode: mode, put: put}
}

// manifest is what registers p's words with the root.
func manifest(p layout.Program) []byte {
	data, err := json.Marshal(contract.Manifest{
		MinReaderVersion: contract.FormatVersion, MinWriterVersion: contract.FormatVersion,
		Program: p.Path, Words: p.Words,
	})
	if err != nil {
		panic("install: " + err.Error()) // only a path that is not UTF-8 comes here
	}
	return append(data, '\n')
}

// record is this home's install record; found is false when there is none.
// A record written here names the installer's place, wherever the run stopped;
// one that does not came with a home moved or copied from another path, and
// what it names is not this home's.
func (c Config) record() (r receipt.Receipt, found bool, err error) {
	path := c.Places.Receipt
	r, err = receipt.Read(path)
	var tooNew *receipt.TooNewError
	switch {
	case errors.As(err, &tooNew):
		return receipt.Receipt{}, false, program.CodeRecordTooNew.Fail(
			map[string]any{"path": path, "min_reader_version": tooNew.Reader, "min_writer_version": tooNew.Writer, "known": receipt.FormatVersion},
			"the install record %s: %v", path, err)
	case err != nil:
		return receipt.Receipt{}, false, program.CodeRecordUnreadable.Fail(map[string]string{"path": path, "error": err.Error()},
			"the install record %s cannot be used: %v", path, err)
	case r.Owned()[c.Places.Installer.Path] == nil:
		return receipt.Receipt{}, false, nil
	}
	return r, true, nil
}

// done says the record and every file already are what this install would
// leave.
func (s *survey) done() bool {
	return !slices.ContainsFunc(s.targets, target.differs) && bytes.Equal(receipt.Encode(s.record), receipt.Encode(s.final))
}

// wordsFree refuses when another component's manifest, one that is not among
// ours, claims one of p's words. A manifest the root sets aside claims
// nothing, so one that cannot be read or judged is passed over, as the root
// passes over it.
func wordsFree(p layout.Program, ours []string) error {
	if p.Manifest == "" {
		return nil
	}
	dir := filepath.Dir(p.Manifest)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return program.IOFailed("reading", dir, err)
	}
	for _, e := range entries {
		component, ok := strings.CutSuffix(e.Name(), ".json")
		file := filepath.Join(dir, e.Name())
		if !ok || slices.Contains(ours, file) || !contract.ValidName(component) {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		m, err := contract.Decode(data)
		if err != nil {
			continue
		}
		for _, w := range m.Words {
			if slices.ContainsFunc(p.Words, func(x contract.Word) bool { return x.Name == w.Name }) {
				return program.CodeWordClaimed.Fail(map[string]string{"word": w.Name, "component": component},
					"the component %s already claims the word %s (%s)", component, w.Name, file)
			}
		}
	}
	return nil
}

// kind is what is at a path.
type kind string

const (
	kindAbsent    kind = "absent"
	kindFile      kind = "file"
	kindSymlink   kind = "symlink"
	kindDirectory kind = "directory"
	kindOther     kind = "other"
)

type state struct {
	kind kind
	sum  string // the fingerprint of a file; "" otherwise
}

func kindOf(info fs.FileInfo) kind {
	m := info.Mode()
	switch {
	case m&fs.ModeSymlink != 0:
		return kindSymlink
	case m.IsRegular():
		return kindFile
	case m.IsDir():
		return kindDirectory
	}
	return kindOther
}

// stateOf looks at path without following a link.
func stateOf(path string) (state, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state{kind: kindAbsent}, nil
	}
	if err != nil {
		return state{}, program.IOFailed("looking at", path, err)
	}
	if k := kindOf(info); k != kindFile {
		return state{kind: k}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return state{}, program.IOFailed("reading", path, err)
	}
	return state{kind: kindFile, sum: sum(data)}, nil
}

// absentDirs lists dir and the directories above it that are not there,
// each before those below it. A path on the way that is there but is not a
// directory, nor a link to one, is in the way.
func absentDirs(dir string) ([]string, error) {
	var out []string
	for d := dir; ; d = filepath.Dir(d) {
		info, err := os.Stat(d)
		if err == nil && info.IsDir() {
			break
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, program.IOFailed("looking at", d, err)
		}
		l, lerr := os.Lstat(d)
		switch {
		case lerr == nil:
			return nil, program.CodeTargetNotOurs.Fail(map[string]string{"path": d, "kind": string(kindOf(l))},
				"%s is in the way: a directory is to be there", d)
		case !errors.Is(lerr, fs.ErrNotExist):
			return nil, program.IOFailed("looking at", d, lerr)
		}
		out = append(out, d)
	}
	slices.Reverse(out)
	return out, nil
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func paths(ts []target) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.file.Path)
	}
	return out
}

func files(ts []target) []receipt.File {
	var out []receipt.File
	for _, t := range ts {
		out = append(out, t.file)
	}
	return out
}

// union is the sorted set of the paths in both lists: a directory always
// sorts before those below it.
func union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}
