// Package run selects the tests of one run, runs them through go test with
// the -exec layer, and maps go test's events onto one outcome per selected
// test.
package run

import (
	"cmp"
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
	ReasonTimeout          = "timeout"           // fail: its package hit the time limit while it ran
	ReasonProcessEnded     = "process_ended"     // fail: the test process ended while it ran
	ReasonSkipped          = "skipped"           // unprocessed: the test skipped itself
	ReasonSubtestSkipped   = "subtest_skipped"   // unprocessed: it passed but one of its subtests skipped
	ReasonBuildFailed      = "build_failed"      // unprocessed: its package did not compile
	ReasonNotStarted       = "not_started"       // unprocessed: its package ran but it never started
	ReasonNoResult         = "no_result"         // unprocessed: it started, its package passed, it has no result
	ReasonStopped          = "stopped"           // unprocessed: the run was stopped before it finished
	ReasonPlatformExcluded = "platform_excluded" // unprocessed: named, but built only on other platforms
	ReasonNotFound         = "not_found"         // unprocessed: named, but no test has this name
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
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	Output  string `json:"output,omitempty"` // tail of what it (or its package) printed, when it did not pass
}

// Selection is the result of applying a Scope to the discovered tests.
type Selection struct {
	Runnable         []discover.Test // to run
	Decided          []Outcome       // selected but known unprocessed without running
	OutOfScope       []discover.Test // built here, outside the scope's tiers
	PlatformExcluded []discover.Test // not selected: built only on other platforms
}

// Select applies s to pkgs. Named tests are selected by exact name in every
// package whatever their tier; otherwise the scope's tiers decide.
func Select(pkgs []discover.Package, s Scope) Selection {
	var sel Selection
	named := map[string]bool{}
	for _, n := range s.Named {
		named[n] = false // not matched yet
	}
	for _, p := range pkgs {
		for _, t := range p.Tests {
			_, isNamed := named[t.Name]
			switch {
			case isNamed:
				named[t.Name] = true
				sel.Runnable = append(sel.Runnable, t)
			case len(named) == 0 && slices.Contains(s.Tiers, t.Tier):
				sel.Runnable = append(sel.Runnable, t)
			case len(named) == 0:
				sel.OutOfScope = append(sel.OutOfScope, t)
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

// SortTests orders tests by package, then name.
func SortTests(ts []discover.Test) {
	slices.SortFunc(ts, func(a, b discover.Test) int {
		return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Name, b.Name))
	})
}
