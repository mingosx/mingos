package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/candidate"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
	"github.com/mingosx/mingos/tools/mingos-test/internal/report"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// Codes of what keeps a plain run from its run record, besides the error
// codes of the verdict and of package candidate the same conditions carry
// there. A plain run reports them in run_record.not_recorded; none of them
// fails the run.
const (
	codeRunOptions       = "run_options"        // tests named, --seed or --timeout given
	codeOutsideCheckout  = "outside_checkout"   // go builds from a directory outside the working tree
	codeKeyFailed        = "key_failed"         // something the key is taken from could not be read
	codeNotAPass         = "not_a_pass"         // not every selected test passed, or none was selected
	codeNewerRecordKept  = "newer_record_kept"  // a record in a newer format holds the key's place
	codeRecordNotWritten = "record_not_written" // writing the record failed
	codeChangedDuringRun = "changed_during_run" // the key taken again after the run is not the one taken before it
)

// NotRecordedCodes lists every code run_record.not_recorded carries.
var NotRecordedCodes = []string{codeRunOptions, codeNoGit, candidate.CodeNotInRepository, candidate.CodeCommitNotFound,
	candidate.CodeNoModule, codeOutsideCheckout, candidate.CodeDirtyWorktree, candidate.CodeNotRecordable,
	codeNoExecutable, codeNoCacheBase, codeGoEnv, codeWordsUnreadable, codeKeyFailed, codeRecordsUnreadable,
	codeNotAPass, codeChangedDuringRun, codeNewerRecordKept, codeRecordNotWritten}

// ledger is what a plain run knows of its run record before any test
// starts: the key and the store with what Find made of the key's file, or
// why no record can be looked up.
type ledger struct {
	key     record.RunKey
	store   record.Store
	records *report.RecordsDir
	found   record.FoundRun
	why     *report.Reason // set when no record is looked up or written
}

// plain is a run of the working tree as it is: it stands on the run record
// of its key when there is one, and otherwise runs and, when every
// selected test passed, writes one.
func (a *App) plain(ctx context.Context, tmp string, start time.Time) int {
	t := trial{dir: a.Dir, scope: a.scope(), read: a.readWorkingTree}
	pre, sel, err := a.ready(ctx, tmp, t)
	if err != nil {
		return a.fail(ctx, err)
	}
	l := a.ledger(ctx, tmp, pre, t.scope)
	if l.found.Status == record.Hit {
		return a.standOn(ctx, start, t, pre, l)
	}
	sum, code, err := a.execute(ctx, tmp, start, t, pre, sel)
	if err != nil {
		return a.fail(ctx, err)
	}
	sum.RunRecord = a.settle(ctx, tmp, pre, t.scope, &sum, code, l)
	return report.Delivered(code, a.Out.Summary(sum))
}

// ledger takes the key of the run and looks its record up, cheapest check
// first; the first that fails says why nothing is looked up.
func (a *App) ledger(ctx context.Context, tmp string, pre prepared, scope run.Scope) ledger {
	var l ledger
	l.why = a.runKey(ctx, tmp, pre, scope, &l)
	if l.why != nil {
		return l
	}
	found, err := l.store.FindRun(l.key)
	if err != nil {
		l.why = &report.Reason{Code: codeRecordsUnreadable, Message: "the run record cannot be read, so it is neither trusted nor replaced: " + err.Error()}
		return l
	}
	l.found = found
	return l
}

// runKey fills the key and the store of l, or says why there is none.
func (a *App) runKey(ctx context.Context, tmp string, pre prepared, scope run.Scope, l *ledger) *report.Reason {
	switch {
	case len(a.Request.Names) > 0:
		return &report.Reason{Code: codeRunOptions, Message: "tests are named on the command line: a run of some tests stands for no other run"}
	case a.Request.SeedGiven:
		return &report.Reason{Code: codeRunOptions, Message: "--seed is given: a replay runs its tests"}
	case a.Request.TimeoutGiven:
		return &report.Reason{Code: codeRunOptions, Message: "--timeout is given: a green under another time limit stands for no other run"}
	case a.GitPath == "":
		return &report.Reason{Code: codeNoGit, Message: "git is not on PATH, so the commit cannot be told"}
	}
	g := candidate.Git{Path: a.GitPath, Env: a.Env}
	c, err := candidate.Resolve(ctx, g, a.Dir, "HEAD")
	if err != nil {
		return reasonOf(err)
	}
	if why := a.withinCheckout(ctx, pre, c); why != nil {
		return why
	}
	ignored, err := candidate.AsCommitted(ctx, g, c, tmp)
	if err != nil {
		return reasonOf(err)
	}
	settings, err := candidate.RepositorySettings(ctx, g, c)
	if err != nil {
		return reasonOf(err)
	}
	base, err := basedir.Cache(a.Cache)
	if err != nil {
		return &report.Reason{Code: codeNoCacheBase, Message: "no cache base directory for the run records: " + err.Error()}
	}
	entry, err := fileSum(a.Self)
	if err != nil {
		return &report.Reason{Code: codeNoExecutable, Message: "reading this program to fingerprint it: " + err.Error()}
	}
	goEnv, _, err := a.goSettings(ctx, tmp)
	if err != nil {
		return reasonOf(err)
	}
	given, words, err := a.wordList()
	if err != nil {
		return &report.Reason{Code: codeWordsUnreadable, Message: "the word list named by its variable cannot be read: " + err.Error()}
	}
	l.key = record.RunKey{
		Key:     record.Key{Tree: c.Tree, Dir: c.Module, Entry: entry, GoEnv: goEnv, Env: a.testEnv(), WordsGiven: given, Words: words},
		Ignored: ignored, Settings: settings, Tiers: scope.Tiers, Switches: a.switchesOn(pre.packages),
	}
	l.store = record.Store{Dir: record.Dir(base.Path), Now: a.Now}
	l.records = &report.RecordsDir{Path: l.store.Dir, Source: base.Source, Ignored: base.Ignored}
	return nil
}

// withinCheckout says why go builds from outside the commit's checkout:
// the module go runs is not the one the commit holds there, or the main
// module, a replace with a local path or the go.work go uses lies outside
// the working tree, links followed. nil when it does not.
func (a *App) withinCheckout(ctx context.Context, pre prepared, c candidate.Candidate) *report.Reason {
	if root, err := filepath.EvalSymlinks(pre.root); err != nil || root != filepath.Join(c.Top, filepath.FromSlash(c.Module)) {
		return &report.Reason{Code: codeOutsideCheckout, Message: fmt.Sprintf("go runs the module at %s; the nearest go.mod of commit %s above this directory is at %q in %s",
			pre.root, c.Commit, c.Module, c.Top)}
	}
	out, err := pre.goChild.Output(ctx, "env", "-json", "GOWORK")
	if err != nil {
		return &report.Reason{Code: codeGoEnv, Message: err.Error()}
	}
	var env struct{ GOWORK string }
	if err := json.Unmarshal(out, &env); err != nil {
		return &report.Reason{Code: codeGoEnv, Message: fmt.Sprintf("go env output: %v", err)}
	}
	if env.GOWORK != "" && env.GOWORK != "off" && !inside(c.Top, env.GOWORK) {
		return &report.Reason{Code: codeOutsideCheckout, Message: "go uses the workspace file " + env.GOWORK + ", outside the working tree " + c.Top}
	}
	out, err = pre.goChild.Output(ctx, "list", "-m", "-json", "all")
	if err != nil {
		return &report.Reason{Code: codeGoEnv, Message: err.Error()}
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var m struct {
			Path    string
			Main    bool
			Dir     string
			Replace *struct{ Version string }
		}
		if err := dec.Decode(&m); err != nil {
			return &report.Reason{Code: codeGoEnv, Message: fmt.Sprintf("go list -m output: %v", err)}
		}
		local := m.Main || (m.Replace != nil && m.Replace.Version == "")
		if local && !inside(c.Top, m.Dir) {
			return &report.Reason{Code: codeOutsideCheckout, Message: fmt.Sprintf("go builds module %s from %q, outside the working tree %s", m.Path, m.Dir, c.Top)}
		}
	}
	return nil
}

// inside says the path, links followed, lies in top, a real path.
func inside(top, path string) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(top, real)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// switchesOn lists the switch variables the module's tests declare that
// are on, once each.
func (a *App) switchesOn(pkgs []discover.Package) []string {
	var on []string
	for _, p := range pkgs {
		for _, t := range p.Tests {
			if t.Switch != "" && a.switchedOn(t.Switch) && !slices.Contains(on, t.Switch) {
				on = append(on, t.Switch)
			}
		}
	}
	return on
}

// reasonOf is the reason an error gives: its own code when it has one.
func reasonOf(err error) *report.Reason {
	var e *cli.Error
	if errors.As(err, &e) {
		return &report.Reason{Code: e.Code, Message: e.Message}
	}
	return &report.Reason{Code: codeKeyFailed, Message: err.Error()}
}

// standOn reports a run its record stands for: no test runs. What the
// summary says of the run — seed, parallelism, outcomes, the tests left
// out — is what the recorded run observed; the readings and the duration
// are this run's own.
func (a *App) standOn(ctx context.Context, start time.Time, t trial, pre prepared, l ledger) int {
	rec := l.found.Record
	outcomes := []run.Outcome{}
	for _, x := range rec.Run.Passed {
		outcomes = append(outcomes, run.Outcome{Package: x.Package, Test: x.Test, Tier: x.Tier, Outcome: run.Pass})
	}
	run.SortOutcomes(outcomes)
	switched := []run.SwitchedOff{}
	for _, x := range rec.Run.SwitchedOff {
		switched = append(switched, run.SwitchedOff{Package: x.Package, Test: x.Test, Variable: x.Variable})
	}
	reads := t.read(ctx, pre.root)
	_ = a.Out.Start(report.Start{Type: "start", Version: command.Version, RunID: a.RunID, Command: a.Command,
		Scope: t.scope, Seed: rec.Run.Seed, SeedSource: seedFromRecord, Parallelism: rec.Run.Parallelism, Selected: len(outcomes)})
	sum := report.Summary{Type: "summary", Version: command.Version, RunID: a.RunID, Scope: t.scope, Command: a.Command,
		ModuleRoot: pre.root, Readings: reads, Seed: rec.Run.Seed, SeedSource: seedFromRecord, Parallelism: rec.Run.Parallelism,
		Timeout: a.timeout(), DurationMS: a.Now().Sub(start).Milliseconds(), GoCache: pre.cache,
		Outcomes: outcomes, PlatformExcluded: tests(rec.Run.PlatformExcluded), OutOfScope: tests(rec.Run.OutOfScope), SwitchedOff: switched,
		RunRecord: &report.RunRecord{Reused: true, RunID: rec.Run.RunID, RecordWritten: rec.Written.Format(time.RFC3339Nano), Records: l.records}}
	return report.Delivered(sum.Count(), a.Out.Summary(sum))
}

func tests(ts []record.Test) []discover.Test {
	out := []discover.Test{}
	for _, x := range ts {
		out = append(out, discover.Test{Package: x.Package, Name: x.Test, Tier: x.Tier})
	}
	return out
}

func recordTests(ts []discover.Test) []record.Test {
	var out []record.Test
	for _, x := range ts {
		out = append(out, record.Test{Package: x.Package, Test: x.Name, Tier: x.Tier})
	}
	return out
}

// settle says what became of the run record of a run that ran: written
// when every selected test passed, the key could be taken, and the key
// taken again now that the run is over is the same. What changed between
// the first look at the key and the end of the run shows, unless it was
// undone in between. What changed after the tests were found and before
// the first look shows only when the first look itself refuses it (a
// dirty working tree, a setting that names another file); anything else
// it keys as it finds it, while the tests found are those of the state
// before.
// The exit code stays the outcomes' own whatever happens to the record.
func (a *App) settle(ctx context.Context, tmp string, pre prepared, scope run.Scope, sum *report.Summary, code int, l ledger) *report.RunRecord {
	rr := &report.RunRecord{RerunReason: rerunReason(l.found.Status), Records: l.records}
	switch {
	case l.why != nil:
		rr.NotRecorded = l.why
		return rr
	case code != cli.ExitOK || ctx.Err() != nil:
		rr.NotRecorded = &report.Reason{Code: codeNotAPass, Message: fmt.Sprintf("%d of %d selected tests passed: only a run in which every selected test passed, at least one, is recorded",
			sum.Counts.Passed, sum.Counts.Selected)}
		return rr
	}
	var after ledger
	if why := a.runKey(ctx, tmp, pre, scope, &after); why != nil {
		rr.NotRecorded = &report.Reason{Code: codeChangedDuringRun, Message: "after the run the key cannot be taken again (" + why.Code + "): " + why.Message}
		return rr
	}
	if !after.key.Same(l.key) {
		rr.NotRecorded = &report.Reason{Code: codeChangedDuringRun, Message: "what the key is taken from changed while the run was going (the working tree, the repository's settings, this program, go's settings, the word list): the run did not run on one state"}
		return rr
	}
	res := record.RunResult{RunID: sum.RunID, Seed: sum.Seed, Parallelism: sum.Parallelism,
		PlatformExcluded: recordTests(sum.PlatformExcluded), OutOfScope: recordTests(sum.OutOfScope)}
	for _, o := range sum.Outcomes {
		res.Passed = append(res.Passed, record.Test{Package: o.Package, Test: o.Test, Tier: o.Tier})
	}
	for _, s := range sum.SwitchedOff {
		res.SwitchedOff = append(res.SwitchedOff, record.SwitchedOff{Package: s.Package, Test: s.Test, Variable: s.Variable})
	}
	err := l.store.WriteRun(l.key, record.RunRecord{Run: res})
	if errors.Is(err, record.ErrNewerKept) {
		rr.NotRecorded = &report.Reason{Code: codeNewerRecordKept, Message: "a record in a newer format holds this key's place; it is left as it is"}
		return rr
	}
	var found record.FoundRun
	if err == nil {
		found, err = l.store.FindRun(l.key) // the record as it lies on disk
	}
	if err == nil && found.Status != record.Hit {
		err = fmt.Errorf("the record written is not recognised (%v)", found.Status)
	}
	if err != nil {
		rr.NotRecorded = &report.Reason{Code: codeRecordNotWritten, Message: "the run record could not be written: " + strings.TrimSpace(err.Error())}
		return rr
	}
	rr.Recorded, rr.RecordWritten = true, found.Record.Written.Format(time.RFC3339Nano)
	return rr
}

// rerunReason is why a record of the key was there and not recognised, as
// the summary says it.
func rerunReason(s record.Status) string {
	switch s {
	case record.Expired:
		return rerunExpired
	case record.Broken:
		return rerunBroken
	case record.Newer:
		return rerunTooNew
	case record.Missing, record.Hit:
	}
	return ""
}
