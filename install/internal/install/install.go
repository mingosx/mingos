// Package install puts a release's root and installer where they run and
// registers the installer's words with the root, and takes them away
// again. Everything it does to a home goes through the install record
// (package receipt) and one side lock (package lock).
//
// An install is one unit, in this order, every step inside the lock:
//
//  1. read the record and the release, and judge the release — complete
//     and as expected — without writing anything;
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
//  6. run each new program's --version on its temporary file, bounded;
//  7. rename the temporary files into place one at a time — installer,
//     manifest, root — and last write the record with the install done.
//
// A failure before the first rename undoes the run: temporary files gone,
// the record as it was, the directories it made removed. Stopped after it,
// the record still holds the install in flight, and the next run — the
// same command, or the first install command — finishes it: a path that
// holds a fingerprint of the record is its own.
//
// It guards against a killed process, not against a power cut: files are
// flushed before they are renamed, directories are not flushed.
//
// Aborted by a signal while a new program's --version runs, it ends that
// program with its process group, undoes the run and ends by the signal; at
// any other moment the signal ends it as a kill would.
//
// Known gaps, by ruling: a first install killed after making the record's
// directory and before the record lands leaves directories the record
// never names — empty, or holding the record's temporary file when it was
// killed between writing and renaming it. An uninstall run then finds no
// record, says it is done and leaves both; an install run clears the
// temporary file and installs. An uninstall killed after removing the
// record and before the directories leaves them empty; a rerun says it is
// done.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	format "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
)

// The bounds of the two waits on something outside.
const (
	LockWait     = time.Minute      // for another install or uninstall to let go of the lock
	VersionLimit = 15 * time.Second // for a new program's --version to end
)

// RootName is the root's program name, as its identity says it (root/contract
// FORMAT.md): the start of its file name in a release directory.
const RootName = format.RootName

// Clock is where the installer reads the time, sleeps and sets timers.
type Clock struct {
	Now   func() time.Time
	Sleep func(time.Duration)
	After func(time.Duration) <-chan time.Time
}

// Config is what the entry read and the command decided, handed down.
type Config struct {
	Places    layout.Places
	Want      release.Want
	Self      program.Identity // this process
	Words     []contract.Word  // the manifest's words, from the command definition
	Child     []string         // the environment of the programs it starts
	PathList  string           // PATH, to say whether the root is found by name
	Forwarded bool             // the root started this process
	Clock     Clock
}

// Want is what a release must hold for this process: both programs built
// from module for this platform.
func Want(module, goos, goarch string) release.Want {
	return release.Want{
		GOOS: goos, GOARCH: goarch,
		Root:      release.Program{Name: format.Root.Name, Package: module + "/" + format.Root.Package},
		Installer: release.Program{Name: format.Installer.Name, Package: module + "/" + format.Installer.Package},
	}
}

// Outcome is how an install or uninstall ended.
type Outcome string

const (
	Installed          Outcome = "installed"
	AlreadyInstalled   Outcome = "already_installed"
	Uninstalled        Outcome = "uninstalled"
	AlreadyUninstalled Outcome = "already_uninstalled"
)

// Source is the release directory an install takes and where its path
// came from.
type Source struct {
	Path string `json:"path"`
	From string `json:"from"` // "option" (--from) or "receipt" (the install record)
}

// Running is a process that runs an older build than the one installed:
// replacing a program's file does not change a process already running it.
type Running struct {
	Program string `json:"program"`
	Commit  string `json:"commit"`
	Why     string `json:"why"`
}

// Result is what an install did, or with DryRun would do.
type Result struct {
	Outcome         Outcome   `json:"outcome"`
	DryRun          bool      `json:"dry_run"`
	Source          Source    `json:"source"`
	InstalledCommit string    `json:"installed_commit"` // the commit of the release now in place
	Writes          []string  `json:"writes"`           // every path written: files replaced, files and directories made, the lock when made
	OnPath          bool      `json:"on_path"`          // a PATH entry is the root's directory
	PathHint        string    `json:"path_hint"`        // what to do when OnPath is false; "" otherwise
	ShadowedBy      string    `json:"shadowed_by"`      // a mingos that PATH finds first; "" when none
	StillOld        []Running `json:"still_running_old"`
	Places          places    `json:"places"`
}

type places struct {
	Root      string `json:"root"`
	Installer string `json:"installer"`
	Manifest  string `json:"manifest"`
	Receipt   string `json:"receipt"`
}

// Install installs the release in from ("" for the one the record names).
// With dryRun it takes no lock and writes nothing: the result is a
// snapshot of what a run now would do, the run's own result being what
// counts.
func Install(c Config, from string, dryRun bool) (Result, error) {
	lockWrites, err := absentDirs(filepath.Dir(c.Places.Lock))
	if err != nil {
		return Result{}, err
	}
	if !exists(c.Places.Lock) {
		lockWrites = append(lockWrites, c.Places.Lock)
	}
	if !dryRun {
		l, err := acquire(c)
		if err != nil {
			return Result{}, err
		}
		defer l.Release()
	}
	s, err := look(c, from)
	if err != nil {
		return Result{}, err
	}
	r := s.result(c, dryRun, lockWrites)
	if r.Outcome == Installed && !dryRun {
		if err := s.apply(c); err != nil {
			return Result{}, err
		}
	}
	r.OnPath, r.ShadowedBy = lookPath(c.PathList, c.Places.Root)
	if !r.OnPath {
		r.PathHint = filepath.Dir(c.Places.Root) + " is not on PATH: add it to PATH to run " + RootName + " by name; the installer changes no shell start-up file"
	}
	return r, nil
}

func acquire(c Config) (*lock.Lock, error) {
	l, err := lock.Acquire(c.Places.Lock, LockWait, lock.Clock{Now: c.Clock.Now, Sleep: c.Clock.Sleep})
	switch {
	case errors.Is(err, lock.ErrBusy):
		return nil, program.Fail(program.CodeBusy, map[string]string{"lock": c.Places.Lock, "wait": LockWait.String()},
			"another install or uninstall held %s for %s", c.Places.Lock, LockWait)
	case err != nil:
		return nil, program.IOFailed("locking", c.Places.Lock, err)
	}
	return l, nil
}

// survey is what an install found, before it writes anything.
type survey struct {
	record  receipt.Receipt
	found   bool // a record is there
	source  Source
	rel     release.Release
	targets []target // in commit order: installer, manifest, root
	dirs    []string // directories to make, each before those below it
	final   receipt.Receipt
}

// target is one file to put in place.
type target struct {
	file receipt.File // role, path and the fingerprint it will hold
	data []byte
	mode fs.FileMode
	now  state // what is at the path now
}

func (t target) differs() bool { return t.now.sum != t.file.SHA256 }

// look is steps 1 to 3: everything an install reads and judges.
func look(c Config, from string) (*survey, error) {
	s := &survey{}
	var err error
	if s.record, s.found, err = readRecord(c.Places.Receipt); err != nil {
		return nil, err
	}
	if s.source, err = sourceOf(c, from, s.record); err != nil {
		return nil, err
	}
	if s.rel, err = release.Take(s.source.Path, c.Want); err != nil {
		return nil, withSourceHint(c, s.source.Path, err)
	}
	manifest, err := json.Marshal(contract.Manifest{
		MinReaderVersion: contract.FormatVersion, MinWriterVersion: contract.FormatVersion,
		Program: c.Places.Installer, Words: c.Words,
	})
	if err != nil {
		panic("install: " + err.Error()) // a manifest holds nothing json cannot encode
	}
	s.targets = []target{
		newTarget(receipt.RoleInstaller, c.Places.Installer, s.rel.Installer.Data, 0o755),
		newTarget(receipt.RoleManifest, c.Places.Manifest, append(manifest, '\n'), 0o644),
		newTarget(receipt.RoleRoot, c.Places.Root, s.rel.Root.Data, 0o755),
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
			return nil, program.Fail(program.CodeTargetNotOurs, map[string]string{"path": t.file.Path, "kind": string(t.now.kind)},
				"%s holds a %s the installer did not put there", t.file.Path, t.now.kind)
		}
	}
	if err := wordsFree(filepath.Dir(c.Places.Manifest), c.Words); err != nil {
		return nil, err
	}
	s.final = receipt.Receipt{
		MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion,
		Source: s.source.Path, Commit: s.rel.Commit, Files: files(s.targets),
		Dirs: union(s.record.AllDirs(), s.dirs),
	}
	return s, nil
}

func newTarget(role receipt.Role, path string, data []byte, mode fs.FileMode) target {
	return target{file: receipt.File{Role: role, Path: path, SHA256: sum(data)}, data: data, mode: mode}
}

func readRecord(path string) (receipt.Receipt, bool, error) {
	r, found, err := receipt.Read(path)
	var tooNew *receipt.TooNewError
	switch {
	case errors.As(err, &tooNew):
		return r, found, program.Fail(program.CodeRecordTooNew,
			map[string]any{"path": path, "min_reader_version": tooNew.Reader, "min_writer_version": tooNew.Writer, "known": receipt.FormatVersion},
			"the install record %s: %v", path, err)
	case err != nil:
		return r, found, program.Fail(program.CodeRecordUnreadable, map[string]string{"path": path, "error": err.Error()},
			"the install record %s cannot be used: %v", path, err)
	}
	return r, found, nil
}

// sourceOf is the release directory to install from: --from, else the
// record's.
func sourceOf(c Config, from string, r receipt.Receipt) (Source, error) {
	switch {
	case from != "":
		return Source{Path: from, From: "option"}, nil
	case r.Source != "":
		return Source{Path: r.Source, From: "receipt"}, nil
	}
	e := program.Fail(program.CodeNoSource, nil, "no release directory: --from was not given and %s names none", c.Places.Receipt)
	e.Hint = GetRelease(c)
	return Source{}, e
}

// withSourceHint fills in the next step when the release directory dir is
// not there — build it again and install from it, or get a release as
// README says — or when its release is newer than this installer reads:
// install it with its own installer.
func withSourceHint(c Config, dir string, err error) error {
	var e *program.Error
	switch {
	case !errors.As(err, &e):
	case e.Code == program.CodeNoSource:
		e.Hint = "build the release directory again at " + dir + " and run " + FirstInstall(c, dir) + "; or " + GetRelease(c)
	case e.Code == program.CodeReleaseTooNew:
		e.Hint = "run " + FirstInstall(c, dir)
	}
	return err
}

// GetRelease is the way to a release for a machine that has none: README's
// steps, which download one into a directory of its own and start its
// installer there.
func GetRelease(c Config) string {
	return "get a release as README says, " + program.Readme + ": its steps download one into a directory of its own and start its installer, " +
		layout.ReleaseName(program.Name, c.Want.GOOS, c.Want.GOARCH) + ", with install --from that directory"
}

// FirstInstall is the command that installs from the release directory
// dir with that release's own installer — the first install, and the way
// back from any state.
func FirstInstall(c Config, dir string) string {
	prog := filepath.Join(dir, layout.ReleaseName(program.Name, c.Want.GOOS, c.Want.GOARCH))
	return Quote(prog) + " install --from " + Quote(dir)
}

// result is what the run reports, decided before it writes; where PATH
// finds the root is added once the files are in place.
func (s *survey) result(c Config, dryRun bool, lockWrites []string) Result {
	r := Result{Outcome: Installed, DryRun: dryRun, Source: s.source, InstalledCommit: s.rel.Commit, StillOld: []Running{},
		Places: places{Root: c.Places.Root, Installer: c.Places.Installer, Manifest: c.Places.Manifest, Receipt: c.Places.Receipt}}
	r.Writes = append([]string{}, lockWrites...) // a list even when empty
	if s.done() {
		r.Outcome = AlreadyInstalled
	} else {
		r.Writes = append(r.Writes, s.dirs...)
		for _, t := range s.targets {
			if t.differs() {
				r.Writes = append(r.Writes, layout.TempName(t.file.Path), t.file.Path)
			}
		}
		r.Writes = append(r.Writes, layout.TempName(c.Places.Receipt), c.Places.Receipt)
		r.StillOld = s.stillOld(c)
	}
	return r
}

// done says the record and every file already are what this install would
// leave.
func (s *survey) done() bool {
	return !slices.ContainsFunc(s.targets, target.differs) && bytes.Equal(receipt.Encode(s.record), receipt.Encode(s.final))
}

// stillOld lists the processes that go on running the old build once the
// files are replaced: this one, and on a system where the root waits for
// the program it forwards to, the root.
func (s *survey) stillOld(c Config) []Running {
	out := []Running{}
	for _, t := range s.targets {
		switch {
		case !t.differs():
		case t.file.Role == receipt.RoleInstaller && c.Self.Commit != s.rel.Commit:
			out = append(out, Running{Program: program.Name, Commit: c.Self.Commit, Why: "this process; it ends with this install"})
		case t.file.Role == receipt.RoleRoot && c.Forwarded && rootWaits:
			out = append(out, Running{Program: RootName, Why: "the root that forwarded this install waits for it to end"})
		}
	}
	return out
}

// wordsFree refuses when another component's manifest claims one of
// words. A manifest the root sets aside claims nothing, so one that cannot
// be read or judged is passed over, as the root passes over it.
func wordsFree(dir string, words []contract.Word) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return program.IOFailed("reading", dir, err)
	}
	for _, e := range entries {
		component, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || component == layout.Component || !contract.ValidName(component) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		m, err := contract.Decode(data)
		if err != nil {
			continue
		}
		for _, w := range m.Words {
			if slices.ContainsFunc(words, func(x contract.Word) bool { return x.Name == w.Name }) {
				return program.Fail(program.CodeWordClaimed, map[string]string{"word": w.Name, "component": component},
					"the component %s already claims the word %s (%s)", component, w.Name, filepath.Join(dir, e.Name()))
			}
		}
	}
	return nil
}

// kind is what is at a path.
//
//mingos:enum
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
			return nil, program.Fail(program.CodeTargetNotOurs, map[string]string{"path": d, "kind": string(kindOf(l))},
				"%s is in the way: a directory is to be there", d)
		case !errors.Is(lerr, fs.ErrNotExist):
			return nil, program.IOFailed("looking at", d, lerr)
		}
		out = append(out, d)
	}
	slices.Reverse(out)
	return out, nil
}

// exists reports whether p is confirmed there; a path that cannot be
// looked at is not. Its callers want just that: the lock is listed among
// the writes unless it is known to be there already, and a failed
// uninstall names the release's installer unless the manifest is known to
// be there still (that command works either way).
func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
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
