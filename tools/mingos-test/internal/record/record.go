// Package record owns the two records mingos-test leaves so that the same
// content is not run again: the pass record of a verdict, and the run
// record of a plain run (run.go). Records are a derived cache: one file per
// record in Store.Dir (<cache base>/mingos/test), keyed by the items
// FORMAT.md lists under "What goes into the key" (for the run record, what
// they leave out is under "What the key leaves out"), recognised for MaxAge
// after they were written.
// The two formats share their envelope, their store and the way a reader
// judges a file; the format name opens every key, so a key of one format
// never names a file of the other. FORMAT.md beside this file describes
// both formats and samples/ holds the pass record's samples.
package record

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mingosx/mingos/tools/mingos-test/internal/proc"
)

// FormatName names the pass record format in mingos-test's self-description.
const FormatName = "mingos-test.pass-record"

// FormatVersion is the pass record format version this program reads and writes.
const FormatVersion = 1

// MaxAge is how long after it was written a record is recognised.
const MaxAge = 7 * 24 * time.Hour

// Dir is the records directory below a cache base directory.
func Dir(cacheBase string) string { return filepath.Join(cacheBase, "mingos", "test") }

// format is a record format this package owns: its name, and the version
// this program reads and writes.
type format struct {
	name    string
	version int
}

var passFormat = format{name: FormatName, version: FormatVersion}

// Key is the key of a verdict's pass record: the items FORMAT.md lists
// under the pass record's "What goes into the key". Every field takes part
// in the key; nothing else does. Only its fingerprint is ever written.
type Key struct {
	Tree  string            // tree object id of the candidate commit
	Dir   string            // the module's directory in the tree, slash-separated, "" at the top
	Entry string            // fingerprint of the program that judges (the running mingos-test): its rules decide the outcome
	GoEnv []byte            // go's settings: GOVERSION, GOOS, GOARCH and the whole of go env -changed -json, asked with the caller's own environment
	Env   map[string]string // whitelisted variables as the tests see them; a variable not set is absent
	// WordsGiven says a word list was given; Words is its content then.
	WordsGiven bool
	Words      []byte
}

// keyHash hashes the items of a key: each is written as its length
// (unsigned varint) and its bytes, so no two keys share a hash however
// their values run together. The format's name and version come first.
type keyHash struct{ hash.Hash }

func newKeyHash(f format) keyHash {
	h := keyHash{sha256.New()}
	h.item([]byte(f.name))
	h.item(binary.AppendUvarint(nil, uint64(f.version)))
	return h
}

func (h keyHash) item(b []byte) {
	h.Write(binary.AppendUvarint(nil, uint64(len(b))))
	h.Write(b)
}

func (h keyHash) count(n int) { h.item(binary.AppendUvarint(nil, uint64(n))) }

func (h keyHash) sum() string { return "sha256:" + hex.EncodeToString(h.Sum(nil)) }

// items writes the key's fields, in FORMAT.md's order.
func (k Key) items(h keyHash) {
	h.item([]byte(k.Tree))
	h.item([]byte(k.Dir))
	h.item([]byte(k.Entry))
	h.item(k.GoEnv)
	names := make([]string, 0, len(k.Env))
	for n := range k.Env {
		names = append(names, n)
	}
	slices.Sort(names)
	h.count(len(names))
	for _, n := range names {
		h.item([]byte(n))
		h.item([]byte(k.Env[n]))
	}
	if k.WordsGiven {
		h.item([]byte{1})
		h.item(k.Words)
	} else {
		h.item([]byte{0})
	}
}

// fingerprint is the key as the pass record holds it.
func (k Key) fingerprint() string {
	h := newKeyHash(passFormat)
	k.items(h)
	return h.sum()
}

// fileName is where the record of a key with fingerprint fp lives in the
// store.
func fileName(fp string) string { return strings.TrimPrefix(fp, "sha256:") + ".json" }

// Test is one test a passing run ran, or left out.
type Test struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Tier    int    `json:"tier"`
}

// Record is what a passing verdict leaves.
type Record struct {
	Written time.Time // when the record was written, by the writer's clock
	Attempt int       // which real run of this content passed: 1 for the first
	Run     Run       // what that run observed
}

// Run is what the passing run observed, as its summary reported it.
type Run struct {
	Fingerprint      string `json:"fingerprint"` // content fingerprint
	Seed             int64  `json:"seed"`
	Parallelism      int    `json:"parallelism"`
	Passed           []Test `json:"passed"`            // the tests that passed
	PlatformExcluded []Test `json:"platform_excluded"` // tests built only on other systems, not selected
}

// Status is what Find made of the record of a key.
//
//mingos:enum
type Status int

// The statuses Find reports.
const (
	Missing Status = iota // no record of this key
	Hit                   // recognised: reuse it
	Expired               // written longer than MaxAge ago: run again
	Broken                // unreadable, or not a record of this key: discarded, run again
	Newer                 // written in a newer format: left alone, run again
)

// statusNames are the statuses as messages name them.
var statusNames = [...]string{Missing: "missing", Hit: "hit", Expired: "expired", Broken: "broken", Newer: "newer"}

func (s Status) String() string {
	if int(s) < len(statusNames) {
		return statusNames[s]
	}
	return fmt.Sprintf("status %d", int(s))
}

// Found is the result of Find.
type Found struct {
	Status Status
	Record Record // set for Hit and Expired
}

// Store keeps records in Dir; Now is its clock.
type Store struct {
	Dir string
	Now func() time.Time
}

// Find looks up the record of k. A file that cannot be read at all (not
// missing: no permission, a directory in its place) is an error, not a
// broken record: what is there is unknown.
func (s Store) Find(k Key) (Found, error) {
	st, f, err := find[passFile](s, k.fingerprint())
	if err != nil {
		return Found{}, err
	}
	found := Found{Status: st}
	if st == Hit || st == Expired {
		found.Record = f.record()
	}
	return found, nil
}

// ErrNewerKept is Write's answer when the place of the key's record holds a
// record in a newer format: it is left as it is, and nothing is written.
var ErrNewerKept = errors.New("record: a record in a newer format holds this key's place; it is left as it is")

// Write stores r as the record of k, stamped with s.Now(), replacing the
// file in one rename. A record in a newer format in its place is never
// overwritten: Write returns ErrNewerKept.
func (s Store) Write(k Key, r Record) error {
	run := r.Run
	run.Passed, run.PlatformExcluded = nonNil(run.Passed), nonNil(run.PlatformExcluded)
	return write(s, k.fingerprint(), &passFile{Attempt: r.Attempt, Run: &run})
}

// Decode reads one pass record file. A file that cannot be used comes back
// as a *Error.
func Decode(data []byte) (Record, error) {
	f, err := decode[passFile](data)
	if err != nil {
		return Record{}, err
	}
	return f.record(), nil
}

func nonNil[T any](ts []T) []T {
	if ts == nil {
		return []T{}
	}
	return ts
}

// head is what a record file holds in either format, besides its body.
type head struct {
	MinReaderVersion *int      `json:"min_reader_version"`
	MinWriterVersion *int      `json:"min_writer_version"`
	Key              string    `json:"key"`
	Written          time.Time `json:"written"`
}

// recordFile is a record file of one format as it lies on disk.
type recordFile interface {
	format() format
	envelope() *head
	// check says what the body lacks that FORMAT.md requires; nil when
	// nothing.
	check() error
}

// fileOf is a pointer to a record file type F.
type fileOf[F any] interface {
	*F
	recordFile
}

// passFile is a pass record as it lies on disk.
type passFile struct {
	head
	Attempt int  `json:"attempt"`
	Run     *Run `json:"run"`
}

func (*passFile) format() format    { return passFormat }
func (f *passFile) envelope() *head { return &f.head }

func (f *passFile) check() error {
	switch {
	case f.Attempt < 1:
		return fmt.Errorf("attempt %d is not a positive integer", f.Attempt)
	case f.Run == nil || f.Run.Passed == nil || f.Run.PlatformExcluded == nil:
		return errors.New("run, or its passed or platform_excluded list, is missing")
	}
	return nil
}

func (f *passFile) record() Record {
	return Record{Written: f.Written, Attempt: f.Attempt, Run: *f.Run}
}

// find looks up the record file of fingerprint fp in F's format and judges
// it as FORMAT.md says a reader does. The file is returned for Hit and
// Expired.
func find[F any, P fileOf[F]](s Store, fp string) (Status, P, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir, fileName(fp)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Missing, nil, nil
	case err != nil:
		return 0, nil, err
	}
	f, err := decode[F, P](data)
	switch {
	case isTooNew(err):
		return Newer, nil, nil
	case err != nil:
		return Broken, nil, nil
	case newerWriter(f):
		return Newer, nil, nil
	case f.envelope().Key != fp:
		return Broken, nil, nil
	}
	age := s.Now().Sub(f.envelope().Written)
	switch {
	case age < 0: // written "later" than now: its age cannot be told
		return Broken, nil, nil
	case age > MaxAge:
		return Expired, f, nil
	}
	return Hit, f, nil
}

// write stores f as the record file of fingerprint fp, stamped with
// s.Now(), replacing the file in one rename; a record in a newer format in
// its place is left as it is (ErrNewerKept).
func write[F any, P fileOf[F]](s Store, fp string, f P) error {
	path := filepath.Join(s.Dir, fileName(fp))
	if old, err := os.ReadFile(path); err == nil {
		o, err := decode[F, P](old)
		if isTooNew(err) || (err == nil && newerWriter(o)) {
			return ErrNewerKept
		}
	}
	v := f.format().version
	*f.envelope() = head{MinReaderVersion: &v, MinWriterVersion: &v, Key: fp, Written: s.Now().UTC()}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	s.sweep()
	return replace(path, append(data, '\n'))
}

func newerWriter(f recordFile) bool { return *f.envelope().MinWriterVersion > f.format().version }

func isTooNew(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Problem == ProblemTooNew
}

// tempPrefix starts the name of a record being written; the writer's
// process id follows.
const tempPrefix = ".tmp-"

// staleTemp is how old a temporary file of a writer that is gone must be
// before it is removed.
const staleTemp = time.Hour

// sweep removes what writers killed half way left in the directory:
// temporary files of this store whose writer is no longer running and
// that are older than staleTemp. A failure only leaves them for later.
func (s Store) sweep() {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		pid, ok := tempWriter(e.Name())
		if !ok || proc.Alive(pid) {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && s.Now().Sub(fi.ModTime()) > staleTemp {
			_ = os.Remove(filepath.Join(s.Dir, e.Name()))
		}
	}
}

// tempWriter reads the writer's process id from a temporary file's name.
func tempWriter(name string) (int, bool) {
	rest, ok := strings.CutPrefix(name, tempPrefix)
	digits, _, cut := strings.Cut(rest, "-")
	if !ok || !cut {
		return 0, false
	}
	pid, err := strconv.Atoi(digits)
	return pid, err == nil && pid > 0
}

// replace writes data to a temporary file in path's directory and renames
// it over path; the temporary file never outlives a failure.
func replace(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Problem says why a record file cannot be used.
type Problem string

// The problems Decode reports.
const (
	ProblemUnparsable Problem = "unparsable" // not a record: unreadable, cut short, missing fields
	ProblemTooNew     Problem = "too_new"    // written in a format newer than this program reads
)

// Error is a record file that cannot be used.
type Error struct {
	Problem Problem
	Err     error
}

func (e *Error) Error() string { return string(e.Problem) + ": " + e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// decode judges a record file of F's format in the order FORMAT.md gives:
// a key held twice first, then the versions, then every field. Fields a
// newer writer added are ignored; in a file of this version they make it
// unparsable.
func decode[F any, P fileOf[F]](data []byte) (P, error) {
	refuse := func(p Problem, format string, args ...any) (P, error) {
		return nil, &Error{Problem: p, Err: fmt.Errorf(format, args...)}
	}
	f := P(new(F))
	version := f.format().version
	var v struct {
		Reader *int `json:"min_reader_version"`
		Writer *int `json:"min_writer_version"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	// Before the versions are read: a version field held twice has no
	// one value to judge by.
	if err := keysOnce(data); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	switch {
	case v.Reader == nil || v.Writer == nil:
		return refuse(ProblemUnparsable, "min_reader_version and min_writer_version must both be present")
	case *v.Reader > version:
		return refuse(ProblemTooNew, "min_reader_version %d is above %d, the version this reader knows", *v.Reader, version)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if *v.Writer <= version {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(f); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	h := f.envelope()
	switch {
	case !validKey(h.Key):
		return refuse(ProblemUnparsable, "key %q is not sha256: and 64 lower-case hex digits", h.Key)
	case h.Written.IsZero():
		return refuse(ProblemUnparsable, "written is missing")
	}
	if err := f.check(); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	return f, nil
}

// keysOnce refuses a key that appears twice in one object, anywhere:
// readers differ in which copy they keep, so neither is trusted.
func keysOnce(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // a float64 would refuse valid numbers beyond its range
	return keysOnceIn(dec)
}

func keysOnceIn(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	open, ok := tok.(json.Delim)
	if !ok {
		return nil // a scalar
	}
	seen := map[string]bool{}
	for dec.More() {
		if open == '{' {
			k, err := dec.Token()
			if err != nil {
				return err
			}
			if seen[k.(string)] {
				return fmt.Errorf("key %q appears twice in one object", k)
			}
			seen[k.(string)] = true
		}
		if err := keysOnceIn(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token() // the closing delimiter
	return err
}

func validKey(k string) bool {
	digits, ok := strings.CutPrefix(k, "sha256:")
	if !ok || len(digits) != sha256.Size*2 || strings.ToLower(digits) != digits {
		return false
	}
	_, err := hex.DecodeString(digits)
	return err == nil
}
