package run

import (
	"encoding/json"
	"strings"

	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
)

// Judge maps the events of go test -json onto one outcome per selected
// test. A failure is final the moment go test reports it; a pass or a skip
// is final only when its package ends, since the test process can still
// fail after it. Once the run is stopped nothing more is decided: whatever
// go reports from then on may be the stop's own doing.
//
// Events of several packages may come interleaved: everything is kept per
// package. A Judge is used from one goroutine.
type Judge struct {
	// Progress, when set, is told each step as it happens.
	Progress func(Progress)
	// TimedOut, when set, reports whether a package hit its time limit (the
	// -exec layer's records). It is asked only about a package that failed.
	TimedOut func(importPath string) bool

	selected map[string][]discover.Test // package → its selected tests, in order
	tests    map[testKey]*testState
	pkgs     map[string]*pkgState
	stopped  bool
	reported bool // go reported at least one package event
	stray    tail // lines that are not events
}

type testKey struct{ pkg, name string }

type testState struct {
	test       discover.Test
	ran        bool
	subSkipped bool
	final      string   // go test's own result: pass, fail or skip; "" while it has none
	decided    *Outcome // final; nil until then
	out        tail
}

type pkgState struct {
	failed      bool
	buildFailed bool
	out         tail
}

// NewJudge judges the selected tests.
func NewJudge(selected []discover.Test) *Judge {
	j := &Judge{selected: map[string][]discover.Test{}, tests: map[testKey]*testState{}, pkgs: map[string]*pkgState{}}
	for _, t := range selected {
		j.selected[t.Package] = append(j.selected[t.Package], t)
		j.tests[testKey{t.Package, t.Name}] = &testState{test: t}
	}
	return j
}

// event is one line of go test -json.
type event struct {
	Action      string
	Package     string
	ImportPath  string // build-output and build-fail lines carry this instead
	Test        string
	Output      string
	OutputType  string // "frame" on the === RUN / --- PASS lines go adds itself
	FailedBuild string
}

// Event takes one line of go test -json output. A line that is not an
// event is kept as stray output.
func (j *Judge) Event(line []byte) {
	var ev event
	if json.Unmarshal(line, &ev) != nil || ev.Action == "" {
		j.stray.Write(line)
		return
	}
	if ev.Test == "" {
		j.packageEvent(ev)
		return
	}
	top, _, isSub := strings.Cut(ev.Test, "/")
	st := j.tests[testKey{ev.Package, top}]
	if st == nil {
		return // not selected
	}
	switch {
	case ev.Action == "output" && ev.OutputType != "frame":
		st.out.WriteString(ev.Output)
	case ev.Action == "output":
	case isSub && ev.Action == "skip":
		st.subSkipped = true
	case isSub:
	case ev.Action == "run":
		st.ran = true
	case ev.Action == "pass" || ev.Action == "fail" || ev.Action == "skip":
		st.final = ev.Action
		j.tell(Progress{Stage: StageTestEnded, GoResult: ev.Action,
			Outcome: Outcome{Package: st.test.Package, Test: st.test.Name, Tier: st.test.Tier}})
		if ev.Action == "fail" {
			j.decide(st, Fail, ReasonFailed)
		}
	}
}

func (j *Judge) packageEvent(ev event) {
	path := ev.Package
	if path == "" {
		path, _, _ = strings.Cut(ev.ImportPath, " ") // "p [p.test]" on build lines
	}
	j.reported = true
	p := j.pkg(path)
	switch ev.Action {
	case "output", "build-output":
		p.out.WriteString(ev.Output)
	case "build-fail":
		p.failed, p.buildFailed = true, true
	case "fail", "pass", "skip":
		// The package has ended in go test: every test of it still open is
		// decided now, all at once and for good.
		p.failed = p.failed || ev.Action == "fail"
		p.buildFailed = p.buildFailed || ev.FailedBuild != ""
		timedOut := p.failed && j.TimedOut != nil && j.TimedOut(path)
		for _, t := range j.selected[path] {
			st := j.tests[testKey{t.Package, t.Name}]
			o, reason := j.ending(path, st, timedOut)
			j.decide(st, o, reason)
		}
	}
}

func (j *Judge) pkg(path string) *pkgState {
	if j.pkgs[path] == nil {
		j.pkgs[path] = &pkgState{}
	}
	return j.pkgs[path]
}

// ending maps what go test showed about one test of a package that has
// ended onto an outcome.
func (j *Judge) ending(pkg string, st *testState, timedOut bool) (string, string) {
	p := j.pkg(pkg)
	switch {
	case st.final != "" && timedOut && !j.any(pkg, cutOff):
		return Fail, ReasonTimeout // its process hung outside any test, until the package's limit
	case st.final != "" && p.failed && !p.buildFailed && !j.any(pkg, failedOrCut):
		return Fail, ReasonPackageFailed
	case st.final == "pass" && st.subSkipped:
		return Unprocessed, ReasonSubtestSkipped
	case st.final == "pass":
		return Pass, ""
	case st.final == "skip":
		return Unprocessed, ReasonSkipped
	case st.ran && timedOut:
		return Fail, ReasonTimeout
	case st.ran && p.failed:
		return Fail, ReasonProcessEnded
	case st.ran:
		return Unprocessed, ReasonNoResult
	case p.buildFailed:
		return Unprocessed, ReasonBuildFailed
	}
	return Unprocessed, ReasonNotStarted
}

// cutOff: the test was running when its process ended.
func cutOff(st *testState) bool { return st.ran && st.final == "" }

// failedOrCut: the test accounts for its package failing.
func failedOrCut(st *testState) bool { return st.final == "fail" || cutOff(st) }

func (j *Judge) any(pkg string, f func(*testState) bool) bool {
	for _, t := range j.selected[pkg] {
		if f(j.tests[testKey{t.Package, t.Name}]) {
			return true
		}
	}
	return false
}

// decide fixes a test's outcome once, unless the run is stopped, and tells
// Progress.
func (j *Judge) decide(st *testState, o, reason string) {
	if st.decided != nil || j.stopped {
		return
	}
	out := j.withOutput(st, o, reason)
	st.decided = &out
	j.tell(Progress{Stage: StageDecided, Outcome: out})
}

func (j *Judge) withOutput(st *testState, o, reason string) Outcome {
	out := Outcome{Package: st.test.Package, Test: st.test.Name, Tier: st.test.Tier, Outcome: o, Reason: reason}
	if o != Pass {
		out.Output = st.out.String()
		if out.Output == "" {
			out.Output = j.pkg(st.test.Package).out.String()
		}
	}
	return out
}

func (j *Judge) tell(p Progress) {
	if j.Progress != nil {
		j.Progress(p)
	}
}

// Stop says the run is being stopped (the caller aborted, or the reader of
// the output went away): go test will be ended before it reports the rest.
// What is decided stays; nothing is decided after it.
func (j *Judge) Stop() { j.stopped = true }

// Outcomes returns one outcome per selected test, sorted, once go test has
// ended. A test not decided has no result to show: it is unprocessed.
func (j *Judge) Outcomes() []Outcome {
	var outs []Outcome
	for _, ts := range j.selected {
		for _, t := range ts {
			st := j.tests[testKey{t.Package, t.Name}]
			if st.decided != nil {
				outs = append(outs, *st.decided)
				continue
			}
			reason := ReasonNotStarted
			switch {
			case j.stopped:
				reason = ReasonStopped
			case st.ran:
				reason = ReasonNoResult
			}
			outs = append(outs, j.withOutput(st, Unprocessed, reason))
		}
	}
	SortOutcomes(outs)
	return outs
}

// Reported says whether go reported any package at all.
func (j *Judge) Reported() bool { return j.reported }

// Stray is what came on go's stdout that was not an event.
func (j *Judge) Stray() string { return j.stray.String() }
