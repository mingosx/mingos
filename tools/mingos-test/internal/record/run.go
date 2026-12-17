package record

import (
	"errors"
	"slices"
	"time"
)

// RunFormatName names the run record format in mingos-test's
// self-description.
const RunFormatName = "mingos-test.run-record"

// RunFormatVersion is the run record format version this program reads and
// writes.
const RunFormatVersion = 1

var runFormat = format{name: RunFormatName, version: RunFormatVersion}

// RunKey is the key of a plain run's record: what a verdict's key holds,
// taken the same way, and what only a run in a working tree adds. Every
// field takes part in the key and nothing else does; FORMAT.md lists the
// items under the run record's "What goes into the key" and what they
// leave out under "What the key leaves out". Only its fingerprint is ever
// written.
type RunKey struct {
	Key
	Ignored string // fingerprint of the working tree's ignored files, as candidate.AsCommitted takes it
	// Settings is the fingerprint of the repository's own settings files,
	// as candidate.RepositorySettings takes it.
	Settings string
	Tiers    []int // the tiers the run selects
	// Switches are the switch variables the module's tests declare that
	// were on (given a non-empty value).
	Switches []string
}

// fingerprint is the key as the run record holds it.
func (k RunKey) fingerprint() string {
	h := newKeyHash(runFormat)
	k.Key.items(h)
	h.item([]byte(k.Ignored))
	h.item([]byte(k.Settings))
	tiers := slices.Sorted(slices.Values(k.Tiers))
	h.count(len(tiers))
	for _, t := range tiers {
		h.count(t)
	}
	switches := slices.Sorted(slices.Values(k.Switches))
	h.count(len(switches))
	for _, s := range switches {
		h.item([]byte(s))
	}
	return h.sum()
}

// Same says two run keys are one: they name the same record.
func (k RunKey) Same(o RunKey) bool { return k.fingerprint() == o.fingerprint() }

// RunRecord is what a plain run whose every selected test passed leaves.
type RunRecord struct {
	Written time.Time // when the record was written, by the writer's clock
	Run     RunResult // what that run observed
}

// RunResult is what the passing plain run observed, as its summary
// reported it.
type RunResult struct {
	RunID            string        `json:"run_id"` // the run_id of its start line
	Seed             int64         `json:"seed"`
	Parallelism      int           `json:"parallelism"`
	Passed           []Test        `json:"passed"`            // the tests that passed: at least one
	PlatformExcluded []Test        `json:"platform_excluded"` // tests built only on other systems, not selected
	OutOfScope       []Test        `json:"out_of_scope"`      // tests built here, of a tier the run did not select
	SwitchedOff      []SwitchedOff `json:"switched_off"`      // tests behind a switch that was off, not selected
}

// SwitchedOff is a test a run left out because its switch was off.
type SwitchedOff struct {
	Package  string `json:"package"`
	Test     string `json:"test"`
	Variable string `json:"variable"`
}

// FoundRun is the result of FindRun.
type FoundRun struct {
	Status Status
	Record RunRecord // set for Hit and Expired
}

// FindRun looks up the run record of k, as Find looks up a pass record.
func (s Store) FindRun(k RunKey) (FoundRun, error) {
	st, f, err := find[runFile](s, k.fingerprint())
	if err != nil {
		return FoundRun{}, err
	}
	found := FoundRun{Status: st}
	if st == Hit || st == Expired {
		found.Record = f.record()
	}
	return found, nil
}

// WriteRun stores r as the run record of k, as Write stores a pass record:
// stamped with s.Now(), in one rename, never over a record in a newer
// format (ErrNewerKept).
func (s Store) WriteRun(k RunKey, r RunRecord) error {
	run := r.Run
	run.Passed, run.PlatformExcluded = nonNil(run.Passed), nonNil(run.PlatformExcluded)
	run.OutOfScope, run.SwitchedOff = nonNil(run.OutOfScope), nonNil(run.SwitchedOff)
	return write(s, k.fingerprint(), &runFile{Run: &run})
}

// DecodeRun reads one run record file. A file that cannot be used comes
// back as a *Error, with the problems Decode reports.
func DecodeRun(data []byte) (RunRecord, error) {
	f, err := decode[runFile](data)
	if err != nil {
		return RunRecord{}, err
	}
	return f.record(), nil
}

// runFile is a run record as it lies on disk.
type runFile struct {
	head
	Run *RunResult `json:"run"`
}

func (*runFile) format() format    { return runFormat }
func (f *runFile) envelope() *head { return &f.head }

func (f *runFile) check() error {
	switch {
	case f.Run == nil:
		return errors.New("run is missing")
	case f.Run.RunID == "":
		return errors.New("run_id is empty")
	case len(f.Run.Passed) == 0:
		return errors.New("passed is missing or empty: a run that passed ran at least one test")
	case f.Run.PlatformExcluded == nil || f.Run.OutOfScope == nil || f.Run.SwitchedOff == nil:
		return errors.New("run's platform_excluded, out_of_scope or switched_off list is missing")
	}
	return nil
}

func (f *runFile) record() RunRecord { return RunRecord{Written: f.Written, Run: *f.Run} }
