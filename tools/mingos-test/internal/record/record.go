// Package record owns the pass record of mingos-test's verdict: what a
// verdict that passed leaves behind so the same content is not run again.
// Records are a derived cache: one file per record in Store.Dir
// (<cache base>/mingos/test), keyed by everything the tests' outcome
// depends on, recognised for MaxAge after they were written.
//
// Stub left by the tester: the signatures the tests use, no logic yet.
package record

import (
	"time"
)

// FormatName names the record format in mingos-test's self-description.
const FormatName = "mingos-test.pass-record"

// FormatVersion is the record format version this program reads and writes.
const FormatVersion = 1

// MaxAge is how long after it was written a record is recognised.
const MaxAge = 7 * 24 * time.Hour

// Key is everything a verdict's outcome depends on. Every field takes part
// in the key; nothing else does.
type Key struct {
	Tree      string            // tree object id of the candidate commit
	GoVersion string            // the Go version that runs the tests
	GOOS      string            // target system
	GOARCH    string            // target architecture
	Env       map[string]string // whitelisted variables as the tests see them; a variable not set is absent
	// WordsGiven says a word list was given; Words is its content then.
	WordsGiven bool
	Words      []byte
}

// Record is what a passing verdict leaves.
type Record struct {
	Written time.Time // when the record was written, by the writer's clock
	Attempt int       // which real run of this content passed: 1 for the first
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

// Find looks up the record of k.
func (s Store) Find(k Key) (Found, error) {
	return Found{}, nil
}

// Write stores r as the record of k, stamped with s.Now().
func (s Store) Write(k Key, r Record) error {
	return nil
}

// Problem says why a record file cannot be used.
type Problem string

// The problems Decode reports.
const (
	ProblemBroken Problem = "broken"       // not a record: unreadable, cut short, missing fields
	ProblemNewer  Problem = "newer_format" // written in a format newer than FormatVersion
)

// Error is a record file that cannot be used.
type Error struct {
	Problem Problem
	Err     error
}

func (e *Error) Error() string { return string(e.Problem) }

// Decode reads one record file.
func Decode(data []byte) (Record, error) {
	return Record{}, nil
}
