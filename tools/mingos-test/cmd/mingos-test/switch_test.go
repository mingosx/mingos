//go:build unix

package main

// A test behind a switch declares it with //mingos:switch NAME: it is off by
// default, and the caller turns it on by giving the variable NAME a
// non-empty value ([裁] 2026-12-15 06:16: the repository's word scan runs
// only where the private list's path is given). It is a switch someone
// turns on on purpose, not a general way to declare a prerequisite — a
// missing prerequisite stays "not processed" (test standard 5.3). Test
// standard 5.3: a test whose declared switch is off is not selected and is
// listed — 「事先声明了排除的——开关关着的…不算选中，只列出；点了名却被排除的…算没处理完」.
// An empty value counts as not given (test standard 3.3: an empty string
// points nowhere). The harness drops variables with an empty value, so no
// test here hands one over: that case is a known gap, left to code review.
//
// Later, in process (test standard 2.4): selection, the switched_off list and
// a named switched-off test belong to the entry's selection and directive
// parsing (its internal run and discover packages); these tests start the
// whole entry today only because those symbols are not named yet.
//
// Contract read here: the summary field switched_off, a list of
// {package, test, variable}; the reason "switched_off" on a named test
// whose switch is off.

import (
	"encoding/json"
	"strings"
	"testing"
)

const switchVar = "MINGOS_FORBIDDEN_WORDS_FILE"

type switchedOff struct {
	Package  string `json:"package"`
	Test     string `json:"test"`
	Variable string `json:"variable"`
}

func switchedOffList(t *testing.T, r *result) []switchedOff {
	t.Helper()
	var s struct {
		SwitchedOff *[]switchedOff `json:"switched_off"`
	}
	if err := json.Unmarshal(r.terminal, &s); err != nil {
		t.Fatalf("summary does not decode: %v\n%s", err, r.terminal)
	}
	if s.SwitchedOff == nil {
		t.Fatalf("summary has no switched_off list:\n%s", r.terminal)
	}
	return *s.SwitchedOff
}

// Oracle: the sample has one test that needs the variable and one that
// does not. Without the variable: exit 0, only the other test selected and
// passed, the switched one listed with its variable — not run, not counted.
// With the variable: it is selected, passes (it checks the value reached
// its test process through the whitelist), and is not listed.
//
//mingos:tier 2
func TestATestWhoseSwitchIsOffIsListedNotSelected(t *testing.T) {
	t.Parallel()
	const value = "/nonexistent/word-list-for-the-test.txt"
	s := newSample(t, "switched", map[string]string{"n/zz_gen_test.go": genConst("n", "wantValue", value)})
	pkg := s.pkg("n")

	off := runEntry(t, runSpec{dir: s.dir})
	if off.exitCode != 0 {
		t.Fatalf("switch off: exit %d; want 0\n%s", off.exitCode, off.terminal)
	}
	sum := off.summary(t)
	sum.mustOutcomeIn(t, pkg, "TestAlwaysRuns", "pass")
	if _, ran := sum.findIn(pkg, "TestBehindTheSwitch"); ran || sum.Counts.Selected != 1 {
		t.Errorf("switch off: TestBehindTheSwitch has an outcome (or %d selected); it must not be selected", sum.Counts.Selected)
	}
	list := switchedOffList(t, off)
	if len(list) != 1 || list[0].Package != pkg || list[0].Test != "TestBehindTheSwitch" || list[0].Variable != switchVar {
		t.Errorf("switched_off = %+v; want only %s.TestBehindTheSwitch with variable %s", list, pkg, switchVar)
	}

	on := runEntry(t, runSpec{dir: s.dir, env: map[string]string{switchVar: value}})
	if on.exitCode != 0 {
		t.Fatalf("switch on: exit %d; want 0\n%s", on.exitCode, on.terminal)
	}
	onSum := on.summary(t)
	onSum.mustOutcomeIn(t, pkg, "TestBehindTheSwitch", "pass")
	onSum.mustOutcomeIn(t, pkg, "TestAlwaysRuns", "pass")
	if l := switchedOffList(t, on); len(l) != 0 {
		t.Errorf("switch on: switched_off = %+v; want empty", l)
	}
}

// Test standard 5.3「点了名却被排除的不在此列，算没处理完」. Oracle: naming the switched
// test while its variable is not given records it not processed, reason
// switched_off, and the run does not exit 0.
//
//mingos:tier 2
func TestNamingATestWhoseSwitchIsOffRecordsItUnprocessed(t *testing.T) {
	t.Parallel()
	s := newSample(t, "switched", map[string]string{"n/zz_gen_test.go": genConst("n", "wantValue", "")})
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"--", "TestBehindTheSwitch"}})
	assertRegisteredFailure(t, r) // the only selected test was not processed (review r15 低3)
	o := r.summary(t).mustOutcomeIn(t, s.pkg("n"), "TestBehindTheSwitch", "unprocessed")
	if o.Reason != "switched_off" {
		t.Errorf("reason %q; want switched_off", o.Reason)
	}

	// Control (review r14 低5): named with the switch on, it runs and passes.
	const value = "/nonexistent/word-list-for-the-test.txt"
	s2 := newSample(t, "switched", map[string]string{"n/zz_gen_test.go": genConst("n", "wantValue", value)})
	on := runEntry(t, runSpec{dir: s2.dir, args: []string{"--", "TestBehindTheSwitch"}, env: map[string]string{switchVar: value}})
	if on.exitCode != 0 {
		t.Errorf("named with the switch on: exit %d; want 0\n%s", on.exitCode, on.terminal)
	}
	on.summary(t).mustOutcomeIn(t, s2.pkg("n"), "TestBehindTheSwitch", "pass")
}

// A malformed switch directive is rejected like a malformed tier directive
// (review r15 中4): a directive taken with no variable name would keep its
// test switched off however the caller runs it, silently. Oracle: no name,
// and two names, each fail the run with an error object that carries a code
// and, in its details as a malformed tier directive's error does, the file
// and line of the directive. Which code is the implementation's to choose
// (review r17); the details keep it off the catch-all (review r18). The switch's variable is not given
// (review r16 中2): an implementation that took the bad directive as a
// switch would then run cleanly and exit 0.
//
//mingos:tier 2
func TestMalformedSwitchDirectiveIsRejectedNamingTheFile(t *testing.T) {
	t.Parallel()
	for name, directive := range map[string]string{
		"no variable":   "//mingos:switch",
		"two variables": "//mingos:switch MINGOS_FORBIDDEN_WORDS_FILE OTHER",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bad := "package n\n\nimport \"testing\"\n\n// TestBad carries a malformed switch.\n//\n" + directive + "\nfunc TestBad(t *testing.T) {}\n"
			s := newSample(t, "switched", map[string]string{
				"n/zz_gen_test.go": genConst("n", "wantValue", ""),
				"n/bad_test.go":    bad,
			})
			r := runEntry(t, runSpec{dir: s.dir})
			if r.exitCode == 0 || r.exitCode == 2 || r.signaled {
				t.Errorf("exit %d (signaled %v); want a failure that is not a usage error", r.exitCode, r.signaled)
			}
			if !strings.Contains(string(r.terminal), "bad_test.go") {
				t.Errorf("terminal line does not name bad_test.go:\n%s", r.terminal)
			}
			// Not the catch-all (review r18): like a malformed tier directive's
			// error, its details name the file and the line of the directive.
			if code := errorCode(t, r); code == "" {
				t.Errorf("the error object carries no code:\n%s", r.terminal)
			}
			var e struct {
				Details []struct {
					File string `json:"file"`
					Line int    `json:"line"`
				} `json:"details"`
			}
			_ = json.Unmarshal(r.terminal, &e)
			found := false
			for _, d := range e.Details {
				if strings.HasSuffix(d.File, "bad_test.go") && d.Line == 7 {
					found = true
				}
			}
			if !found {
				t.Errorf("error details do not name bad_test.go line 7, where the directive is:\n%s", r.terminal)
			}
		})
	}
}

func errorCode(t *testing.T, r *result) string {
	t.Helper()
	var e struct {
		Type string `json:"type"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal(r.terminal, &e); err != nil || e.Type != "error" {
		t.Fatalf("terminal line is not an error object: %s", r.terminal)
	}
	return e.Code
}
