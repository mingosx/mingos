// Package report holds the result objects of mingos-test and writes them
// out: as JSON Lines for programs, or rendered for a person when stdout is
// a terminal. Both renderings take the same objects.
package report

import (
	"errors"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/readings"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// SeedFromRecord is the seed source of a start line and summary that a
// record stands for: no test runs, the seed is the recorded run's.
const SeedFromRecord = "record"

// Start is the first line of a run: who this run is.
type Start struct {
	Type        string    `json:"type"` // "start"
	Version     string    `json:"version"`
	RunID       string    `json:"run_id"`
	Command     []string  `json:"command"`
	Scope       run.Scope `json:"scope"`
	Seed        int64     `json:"seed"`
	SeedSource  string    `json:"seed_source"`
	Parallelism int       `json:"parallelism"`
	Selected    int       `json:"selected"`
}

// Progress is one step of a run as it happens: a test ended in go test, or
// a test's final outcome, decided when its package ended.
type Progress struct {
	Type string `json:"type"` // "progress"
	run.Progress
}

// GoCache is the build cache the go children use and where that came from.
type GoCache struct {
	Path   string `json:"path"`
	Source string `json:"source"` // "GOCACHE" (given by the caller) or "go env" (Go's own default or setting)
}

// Timeout is the time limit applied to each test package.
type Timeout struct {
	Source  string         `json:"source"`                // "--timeout" or "tier_limits"
	Package string         `json:"per_package,omitempty"` // with --timeout
	Tiers   map[int]string `json:"tier_limits,omitempty"` // per selected test, summed per package
}

// Counts summarise the outcomes.
type Counts struct {
	Selected    int `json:"selected"`
	Passed      int `json:"passed"`
	Failed      int `json:"failed"`
	Unprocessed int `json:"unprocessed"`
}

// Summary is the terminal line of a run that selected tests.
type Summary struct {
	Type    string `json:"type"` // "summary"
	Version string `json:"version"`
	RunID   string `json:"run_id"`
	// Code names the exit code when no selected test got processed.
	Code       string    `json:"code,omitempty"`
	Scope      run.Scope `json:"scope"`
	Command    []string  `json:"command"`
	ModuleRoot string    `json:"module_root"`
	readings.Readings
	Seed             int64             `json:"seed"`
	SeedSource       string            `json:"seed_source"`
	Parallelism      int               `json:"parallelism"`
	Timeout          Timeout           `json:"timeout"`
	DurationMS       int64             `json:"duration_ms"`
	GoCache          GoCache           `json:"gocache"`
	Counts           Counts            `json:"counts"`
	Outcomes         []run.Outcome     `json:"outcomes"`
	PlatformExcluded []discover.Test   `json:"platform_excluded"`
	OutOfScope       []discover.Test   `json:"out_of_scope"`
	SwitchedOff      []run.SwitchedOff `json:"switched_off"` // behind a switch whose variable was not given: not selected, not counted
	Stopped          bool              `json:"stopped"`
	RunnerOutput     string            `json:"runner_output,omitempty"`
	// Verdict is there on a verdict's summary only.
	Verdict *Verdict `json:"verdict,omitempty"`
	// RunRecord is there on a plain run's summary only.
	RunRecord *RunRecord `json:"run_record,omitempty"`
}

// RunRecord is what a plain run did with its run record: exactly one of
// Reused, Recorded and NotRecorded says so.
type RunRecord struct {
	// Reused: the record of this run's key was recognised and no test ran;
	// the summary's counts, outcomes, exclusions and seed are the recorded
	// run's. Recorded: every selected test passed and this run wrote the
	// record.
	Reused   bool `json:"reused"`
	Recorded bool `json:"recorded"`
	// RunID is, when reused, the run_id of the run that wrote the record.
	RunID string `json:"run_id,omitempty"`
	// RecordWritten is when the record reused or written was written
	// (RFC 3339); "" when there is none.
	RecordWritten string `json:"record_written"`
	// RerunReason says why a record of this key was there and not
	// recognised: "", "expired", "broken" or "too_new".
	RerunReason string `json:"rerun_reason"`
	// NotRecorded says why the run neither stood on a record nor wrote one;
	// "" when it did either.
	NotRecorded *Reason `json:"not_recorded,omitempty"`
	// Records is where the records are; absent when there is no cache base.
	Records *RecordsDir `json:"records,omitempty"`
}

// Reason is a condition with a stable code and what it was here.
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Verdict is what a verdict adds to the summary: which commit it judged
// and what it did with the pass record.
type Verdict struct {
	Commit string `json:"commit"` // the named commit's full id
	Tree   string `json:"tree"`   // its tree, which keys the record
	// Reused: a record was recognised and no test ran. Recorded: this
	// verdict wrote a record.
	Reused   bool `json:"reused"`
	Recorded bool `json:"recorded"`
	// RecordWritten is when the record reused or written was written
	// (RFC 3339); "" when there is none.
	RecordWritten string `json:"record_written"`
	// Attempt is which real run of this content this is (of the record
	// reused, when reused): 1, or one more than an expired record's.
	Attempt int `json:"attempt"`
	// RerunReason says why a record of this key was not recognised: "",
	// "expired", "broken" or "too_new".
	RerunReason string `json:"rerun_reason"`
	// RecordError says why the record of a passing verdict could not be
	// written; "" otherwise.
	RecordError string     `json:"record_error,omitempty"`
	Records     RecordsDir `json:"records"`
}

// RecordsDir is where the records are and where that came from.
type RecordsDir struct {
	Path    string `json:"path"`
	Source  string `json:"source"`            // the variable the cache base came from
	Ignored string `json:"ignored,omitempty"` // a variable set but not used (a relative XDG_CACHE_HOME)
}

// Count fills Counts from Outcomes and returns the exit code the outcomes
// call for, naming it in Code when nothing got processed.
func (s *Summary) Count() int {
	c := Counts{Selected: len(s.Outcomes)}
	for _, o := range s.Outcomes {
		switch o.Outcome {
		case run.Pass:
			c.Passed++
		case run.Fail:
			c.Failed++
		default:
			c.Unprocessed++
		}
	}
	s.Counts = c
	code := cli.ExitAttention
	switch {
	case c.Selected == 0:
		code = command.ExitNothingSelected
	case c.Passed+c.Failed == 0:
		code = command.ExitNoneProcessed
	case c.Passed == c.Selected:
		return cli.ExitOK
	default:
		return code
	}
	for _, row := range command.Codes {
		if row.Code == code {
			s.Code = row.Name
		}
	}
	return code
}

// Delivered is the exit code once the terminal line was written with err:
// code itself when it got out, or when the reader went away (the command
// ends by its real result); ExitOutputFailed when stdout refused it.
func Delivered(code int, err error) int {
	if err != nil && !errors.Is(err, cli.ErrBrokenPipe) {
		return command.ExitOutputFailed
	}
	return code
}

// Output is where results go: the machine form or the human rendering.
type Output interface {
	// Help and Version return an error when stdout did not take the
	// output; a reader gone away is not one (the command just ends).
	Help(command.HelpDoc) error
	Version(string) error
	// Start and Progress return an error once nobody reads the output any more.
	Start(Start) error
	Progress(Progress) error
	// Summary and Error, the terminal line, return an error when stdout
	// did not take it: cli.ErrBrokenPipe when the reader went away.
	Summary(Summary) error
	Error(*cli.Error) error
}
