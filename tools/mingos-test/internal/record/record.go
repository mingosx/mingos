// Package record owns the pass record of mingos-test's verdict: what a
// verdict that passed leaves behind so the same content is not run again.
// Records are a derived cache: one file per record in Store.Dir
// (<cache base>/mingos/test), keyed by everything the tests' outcome
// depends on, recognised for MaxAge after they were written. FORMAT.md
// beside this file describes the format and samples/ holds its samples.
package record

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// FormatName names the record format in mingos-test's self-description.
const FormatName = "mingos-test.pass-record"

// FormatVersion is the record format version this program reads and writes.
const FormatVersion = 1

// MaxAge is how long after it was written a record is recognised.
const MaxAge = 7 * 24 * time.Hour

// Dir is the records directory below a cache base directory.
func Dir(cacheBase string) string { return filepath.Join(cacheBase, "mingos", "test") }

// Key is everything a verdict's outcome depends on. Every field takes part
// in the key; nothing else does. Only its fingerprint is ever written.
type Key struct {
	Tree  string            // tree object id of the candidate commit
	Dir   string            // where in the tree the verdict was asked, slash-separated, "" at the top: it decides the module that runs
	GoEnv []byte            // go's settings: GOVERSION, GOOS, GOARCH and the whole of go env -changed -json, asked with the caller's own environment
	Env   map[string]string // whitelisted variables as the tests see them; a variable not set is absent
	// WordsGiven says a word list was given; Words is its content then.
	WordsGiven bool
	Words      []byte
}

// fingerprint is the key as the record holds it: the SHA-256 of an
// encoding in which every field is length-prefixed, so no two keys share
// it however their values run together.
func (k Key) fingerprint() string {
	h := sha256.New()
	field := func(b []byte) {
		h.Write(binary.AppendUvarint(nil, uint64(len(b))))
		h.Write(b)
	}
	field([]byte(FormatName))
	field(binary.AppendUvarint(nil, FormatVersion))
	field([]byte(k.Tree))
	field([]byte(k.Dir))
	field(k.GoEnv)
	names := make([]string, 0, len(k.Env))
	for n := range k.Env {
		names = append(names, n)
	}
	slices.Sort(names)
	field(binary.AppendUvarint(nil, uint64(len(names))))
	for _, n := range names {
		field([]byte(n))
		field([]byte(k.Env[n]))
	}
	if k.WordsGiven {
		field([]byte{1})
		field(k.Words)
	} else {
		field([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// fileName is where the record of k lives in the store.
func (k Key) fileName() string {
	return strings.TrimPrefix(k.fingerprint(), "sha256:") + ".json"
}

// Test is one test a passing verdict ran.
type Test struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Tier    int    `json:"tier"`
}

// Record is what a passing verdict leaves.
type Record struct {
	Written     time.Time // when the record was written, by the writer's clock
	Attempt     int       // which real run of this content passed: 1 for the first
	Fingerprint string    // the content fingerprint of the run's readings
	Passed      []Test    // the tests that passed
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
	data, err := os.ReadFile(filepath.Join(s.Dir, k.fileName()))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Found{Status: Missing}, nil
	case err != nil:
		return Found{}, err
	}
	f, err := decode(data)
	var e *Error
	switch {
	case errors.As(err, &e) && e.Problem == ProblemTooNew:
		return Found{Status: Newer}, nil
	case err != nil:
		return Found{Status: Broken}, nil
	case f.newerWriter():
		return Found{Status: Newer}, nil
	case f.Key != k.fingerprint():
		return Found{Status: Broken}, nil
	}
	r := f.record()
	age := s.Now().Sub(r.Written)
	switch {
	case age < 0: // written "later" than now: its age cannot be told
		return Found{Status: Broken}, nil
	case age > MaxAge:
		return Found{Status: Expired, Record: r}, nil
	}
	return Found{Status: Hit, Record: r}, nil
}

// ErrNewerKept is Write's answer when the place of the key's record holds a
// record in a newer format: it is left as it is, and nothing is written.
var ErrNewerKept = errors.New("record: a record in a newer format holds this key's place; it is left as it is")

// Write stores r as the record of k, stamped with s.Now(), replacing the
// file in one rename. A record in a newer format in its place is never
// overwritten: Write returns ErrNewerKept.
func (s Store) Write(k Key, r Record) error {
	path := filepath.Join(s.Dir, k.fileName())
	if old, err := os.ReadFile(path); err == nil {
		f, err := decode(old)
		var e *Error
		if (errors.As(err, &e) && e.Problem == ProblemTooNew) || (err == nil && f.newerWriter()) {
			return ErrNewerKept
		}
	}
	reader, writer := FormatVersion, FormatVersion
	passed := r.Passed
	if passed == nil {
		passed = []Test{}
	}
	data, err := json.Marshal(file{MinReaderVersion: &reader, MinWriterVersion: &writer, Key: k.fingerprint(),
		Written: s.Now().UTC(), Attempt: r.Attempt, Fingerprint: r.Fingerprint, Passed: passed})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return replace(path, append(data, '\n'))
}

// replace writes data to a temporary file in path's directory and renames
// it over path; the temporary file never outlives a failure.
func replace(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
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
	ProblemTooNew     Problem = "too_new"    // written in a format newer than FormatVersion
)

// Error is a record file that cannot be used.
type Error struct {
	Problem Problem
	Err     error
}

func (e *Error) Error() string { return string(e.Problem) + ": " + e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// file is a record as it lies on disk.
type file struct {
	MinReaderVersion *int      `json:"min_reader_version"`
	MinWriterVersion *int      `json:"min_writer_version"`
	Key              string    `json:"key"`
	Written          time.Time `json:"written"`
	Attempt          int       `json:"attempt"`
	Fingerprint      string    `json:"fingerprint"`
	Passed           []Test    `json:"passed"`
}

func (f file) newerWriter() bool { return *f.MinWriterVersion > FormatVersion }

func (f file) record() Record {
	return Record{Written: f.Written, Attempt: f.Attempt, Fingerprint: f.Fingerprint, Passed: f.Passed}
}

// Decode reads one record file. A file that cannot be used comes back as a
// *Error.
func Decode(data []byte) (Record, error) {
	f, err := decode(data)
	if err != nil {
		return Record{}, err
	}
	return f.record(), nil
}

// decode judges a record file in the order FORMAT.md gives: the versions
// first, then every field. Fields a newer writer added are ignored; in a
// file of this version they make it unparsable.
func decode(data []byte) (file, error) {
	refuse := func(p Problem, format string, args ...any) (file, error) {
		return file{}, &Error{Problem: p, Err: fmt.Errorf(format, args...)}
	}
	var v struct {
		Reader *int `json:"min_reader_version"`
		Writer *int `json:"min_writer_version"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	switch {
	case v.Reader == nil || v.Writer == nil:
		return refuse(ProblemUnparsable, "min_reader_version and min_writer_version must both be present")
	case *v.Reader > FormatVersion:
		return refuse(ProblemTooNew, "min_reader_version %d is above %d, the version this reader knows", *v.Reader, FormatVersion)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return refuse(ProblemUnparsable, "%v", err)
	}
	if !f.newerWriter() {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&file{}); err != nil {
			return refuse(ProblemUnparsable, "%v", err)
		}
	}
	switch {
	case !validKey(f.Key):
		return refuse(ProblemUnparsable, "key %q is not sha256: and 64 lower-case hex digits", f.Key)
	case f.Written.IsZero():
		return refuse(ProblemUnparsable, "written is missing")
	case f.Attempt < 1:
		return refuse(ProblemUnparsable, "attempt %d is not a positive integer", f.Attempt)
	case f.Passed == nil:
		return refuse(ProblemUnparsable, "passed is missing")
	}
	return f, nil
}

func validKey(k string) bool {
	digits, ok := strings.CutPrefix(k, "sha256:")
	if !ok || len(digits) != sha256.Size*2 || strings.ToLower(digits) != digits {
		return false
	}
	_, err := hex.DecodeString(digits)
	return err == nil
}
