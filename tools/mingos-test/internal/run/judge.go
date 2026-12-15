package run

import "github.com/mingosx/mingos/tools/mingos-test/internal/discover"

// Judge maps the events of go test -json onto one outcome per selected
// test. A failure is final the moment go test reports it; a pass or a skip
// is final only when its package ends, since the test process can still
// fail after it.
//
// Stub left by the tester: the signatures the tests use, no logic yet.
type Judge struct {
	// Progress, when set, is told each step as it happens.
	Progress func(Progress)
	// TimedOut, when set, reports whether a package hit its time limit (the
	// -exec layer's records).
	TimedOut func(importPath string) bool
}

// NewJudge judges the selected tests.
func NewJudge(selected []discover.Test) *Judge {
	return &Judge{}
}

// Event takes one line of go test -json output.
func (j *Judge) Event(line []byte) {}

// Stop says the run is being stopped (the caller aborted, or the reader of
// the output went away): go test will be ended before it reports the rest.
func (j *Judge) Stop() {}

// Outcomes returns one outcome per selected test, sorted, once go test has
// ended.
func (j *Judge) Outcomes() []Outcome {
	return nil
}
