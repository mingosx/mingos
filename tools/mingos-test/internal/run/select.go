// Package run selects the tests of one run, runs them through go test with
// the -exec layer, and maps go test's events onto one outcome per selected
// test.
package run

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
)

// Scope is what the caller asked for.
type Scope struct {
	Tiers []int    `json:"tiers"`
	Full  bool     `json:"full"`
	Named []string `json:"named"`
}

// Reasons an outcome carries. A pass carries none.
const (
	ReasonFailed           = "failed"            // fail: the test reported failure
	ReasonTimeout          = "timeout"           // fail: its package hit the time limit, inside this test or outside every test
	ReasonProcessEnded     = "process_ended"     // fail: the test process ended while it ran
	ReasonPackageFailed    = "package_failed"    // fail: it passed, then its test process failed (TestMain after m.Run)
	ReasonSkipped          = "skipped"           // unprocessed: the test skipped itself
	ReasonSubtestSkipped   = "subtest_skipped"   // unprocessed: it passed but one of its subtests skipped
	ReasonBuildFailed      = "build_failed"      // unprocessed: its package did not compile
	ReasonUnparsable       = "unparsable"        // unprocessed: a test file of its package does not parse (the unit names the file when its tests cannot be listed)
	ReasonNotStarted       = "not_started"       // unprocessed: its package ran but it never started
	ReasonNoResult         = "no_result"         // unprocessed: it started, but no result came (its package passed, or go never reported the package)
	ReasonStopped          = "stopped"           // unprocessed: the run was stopped before its package ended
	ReasonPlatformExcluded = "platform_excluded" // unprocessed: named, but built only on other platforms
	ReasonNotFound         = "not_found"         // unprocessed: named, but no test has this name
	ReasonSwitchedOff      = "switched_off"      // unprocessed: named, but its switch is off (its variable not given)
)

// Outcome values.
const (
	Pass        = "pass"
	Fail        = "fail"
	Unprocessed = "unprocessed"
)

// Outcome is one selected test's result.
type Outcome struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Tier    int    `json:"tier"`
	Outcome string `json:"outcome,omitempty"` // always set, except on a "test_ended" progress
	Reason  string `json:"reason,omitempty"`
	File    string `json:"file,omitempty"`   // for an unparsable test file, whose tests cannot be listed
	Output  string `json:"output,omitempty"` // tail of what it (or its package) printed, when it did not pass
}

// Progress stages. A test reports "test_ended" when go test shows its own
// end (GoResult says how, the outcome is not final yet: its test process
// can still fail afterwards), and "decided" when its package ends and its
// outcome is final — the outcome the summary carries.
const (
	StageTestEnded = "test_ended"
	StageDecided   = "decided"
)

// Progress is one step of a run as it happens.
type Progress struct {
	Stage    string `json:"stage"`
	GoResult string `json:"go_result,omitempty"` // pass, fail or skip, on "test_ended"
	Outcome
}

// Selection is the result of applying a Scope to the discovered tests.
type Selection struct {
	Runnable         []discover.Test // to run
	Decided          []Outcome       // selected but known unprocessed without running
	OutOfScope       []discover.Test // built here, outside the scope's tiers
	PlatformExcluded []discover.Test // not selected: built only on other platforms
	SwitchedOff      []SwitchedOff   // not selected: behind a switch that is off
}

// SwitchedOff is a test left out because its switch is off.
type SwitchedOff struct {
	Package  string `json:"package"`
	Test     string `json:"test"`
	Variable string `json:"variable"` // the variable that turns it on when given a non-empty value
}

// Select applies s to pkgs. Named tests are selected by exact name in every
// package whatever their tier; otherwise the scope's tiers decide. A test
// behind a switch takes part only when on reports its variable on: when it
// is off, the test is listed as switched off, or, when named, decided
// unprocessed.
func Select(pkgs []discover.Package, s Scope, on func(variable string) bool) Selection {
	var sel Selection
	named := map[string]bool{}
	for _, n := range s.Named {
		named[n] = false // not matched yet
	}
	for _, p := range pkgs {
		// A package with a test file that does not parse cannot build: its
		// selected tests are decided without running it, and each such file
		// is a unit of its own, since the tests in it cannot be listed.
		for _, u := range p.Unparsable {
			sel.Decided = append(sel.Decided, Outcome{Package: p.ImportPath, Outcome: Unprocessed, Reason: ReasonUnparsable,
				File: u.File, Output: fmt.Sprintf("%s:%d: %s", u.File, u.Line, u.Problem)})
		}
		for _, t := range p.Tests {
			_, isNamed := named[t.Name]
			inScope := isNamed || (len(named) == 0 && slices.Contains(s.Tiers, t.Tier))
			off := t.Switch != "" && !on(t.Switch)
			switch {
			case off && isNamed:
				sel.Decided = append(sel.Decided, decided(t, ReasonSwitchedOff))
			case off && len(named) == 0:
				sel.SwitchedOff = append(sel.SwitchedOff, SwitchedOff{Package: t.Package, Test: t.Name, Variable: t.Switch})
			case off:
			case inScope && len(p.Unparsable) > 0:
				sel.Decided = append(sel.Decided, decided(t, ReasonUnparsable))
			case inScope:
				sel.Runnable = append(sel.Runnable, t)
			case len(named) == 0:
				sel.OutOfScope = append(sel.OutOfScope, t)
			}
			if isNamed {
				named[t.Name] = true
			}
		}
		for _, t := range p.Excluded {
			if _, isNamed := named[t.Name]; isNamed {
				named[t.Name] = true
				sel.Decided = append(sel.Decided, decided(t, ReasonPlatformExcluded))
				continue
			}
			sel.PlatformExcluded = append(sel.PlatformExcluded, t)
		}
	}
	for _, n := range s.Named {
		if !named[n] {
			sel.Decided = append(sel.Decided, decided(discover.Test{Name: n}, ReasonNotFound))
		}
	}
	return sel
}

func decided(t discover.Test, reason string) Outcome {
	return Outcome{Package: t.Package, Test: t.Name, Tier: t.Tier, Outcome: Unprocessed, Reason: reason}
}

// SortOutcomes orders outcomes by package, then test.
func SortOutcomes(os []Outcome) {
	slices.SortFunc(os, func(a, b Outcome) int {
		return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Test, b.Test))
	})
}

// SortSwitchedOff orders switched-off tests by package, then name.
func SortSwitchedOff(ts []SwitchedOff) {
	slices.SortFunc(ts, func(a, b SwitchedOff) int {
		return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Test, b.Test))
	})
}

// SortTests orders tests by package, then name.
func SortTests(ts []discover.Test) {
	slices.SortFunc(ts, func(a, b discover.Test) int {
		return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Name, b.Name))
	})
}
