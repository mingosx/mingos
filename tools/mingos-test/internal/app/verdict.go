package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/candidate"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
	"github.com/mingosx/mingos/tools/mingos-test/internal/readings"
	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
	"github.com/mingosx/mingos/tools/mingos-test/internal/report"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// Error codes of a verdict that cannot start.
const (
	codeNoGit             = "git_not_found"
	codeNoWords           = "no_word_list"
	codeWordsUnreadable   = "word_list_unreadable"
	codeNoCacheBase       = "no_cache_base"
	codeRecordsUnreadable = "records_unreadable"
)

// Reasons a record of the key was not recognised, as the summary says them.
const (
	rerunExpired = "expired"
	rerunBroken  = "broken"
	rerunTooNew  = "too_new"
)

// verdict judges the commit the caller named: it recognises the pass
// record of the commit's content, or runs every test of every tier in a
// copy of that content and records the pass.
func (a *App) verdict(ctx context.Context, tmp string, start time.Time) int {
	switch {
	case a.GoPath == "":
		return a.fail(ctx, cli.NewError(codeNoGo, "go is not on PATH", "put the directory holding the go binary on PATH", nil))
	case a.GitPath == "":
		return a.fail(ctx, cli.NewError(codeNoGit, "git is not on PATH; a verdict takes the commit out of the repository with it",
			"put the directory holding the git binary on PATH", nil))
	}
	words, err := a.words()
	if err != nil {
		return a.fail(ctx, err)
	}
	orig := candidate.Git{Path: a.GitPath, Env: a.Env}
	c, err := candidate.Resolve(ctx, orig, a.Dir, a.Request.Commit)
	if err != nil {
		return a.fail(ctx, err)
	}
	base, err := basedir.Cache(a.Cache)
	if err != nil {
		return a.fail(ctx, cli.NewError(codeNoCacheBase, "no cache base directory for the pass records: "+err.Error(),
			"set "+basedir.VarHome+" (or, on Unix, "+basedir.VarXDGCacheHome+"; on Windows "+basedir.VarLocalAppData+") to an absolute path", nil))
	}
	goEnv, cache, err := a.goSettings(ctx, tmp)
	if err != nil {
		return a.fail(ctx, err)
	}
	key := record.Key{Tree: c.Tree, Dir: c.Prefix, GoEnv: goEnv, Env: a.testEnv(), WordsGiven: true, Words: words}
	store := record.Store{Dir: record.Dir(base.Path), Now: a.Now}
	found, err := store.Find(key)
	if err != nil {
		return a.fail(ctx, cli.NewError(codeRecordsUnreadable, "the pass record cannot be read: "+err.Error(),
			"make the records directory "+store.Dir+" readable, or remove what blocks it", nil))
	}
	v := &report.Verdict{Commit: c.Commit, Tree: c.Tree, Attempt: 1,
		Records: report.RecordsDir{Path: store.Dir, Source: base.Source, Ignored: base.Ignored}}
	switch found.Status {
	case record.Hit:
		return a.reuse(start, v, found.Record, cache)
	case record.Expired:
		v.RerunReason, v.Attempt = rerunExpired, found.Record.Attempt+1
	case record.Broken:
		v.RerunReason = rerunBroken
	case record.Newer:
		v.RerunReason = rerunTooNew
	case record.Missing:
	}

	copyDir := filepath.Join(tmp, "copy")
	if err := candidate.Copy(ctx, orig, c, copyDir); err != nil {
		return a.fail(ctx, err)
	}
	copyGit := candidate.CopyEnv(a.Env, copyDir)
	sum, code, err := a.test(ctx, tmp, start, trial{dir: filepath.Join(copyDir, filepath.FromSlash(c.Prefix)), scope: fullScope(),
		read: func(ctx context.Context, root string) readings.Readings {
			return readings.Committed(ctx, readings.Git{Path: a.GitPath, Env: copyGit, Dir: root}, c.Commit)
		}})
	if err != nil {
		return a.fail(ctx, err)
	}
	sum.Verdict = v
	if code == cli.ExitOK && len(sum.SwitchedOff) > 0 {
		code = cli.ExitAttention // tests left out behind a switch: not a pass
	}
	if code == cli.ExitOK && ctx.Err() == nil {
		code = a.record(&sum, store, key)
	}
	a.Out.Summary(sum)
	return code
}

// record writes the pass record of a verdict that passed and says so in
// its summary; the exit code stays 0 unless the record could not be
// written. A record in a newer format in its place is left alone.
func (a *App) record(sum *report.Summary, store record.Store, key record.Key) int {
	v := sum.Verdict
	rec := record.Record{Attempt: v.Attempt}
	if sum.Fingerprint != nil {
		rec.Fingerprint = *sum.Fingerprint
	}
	for _, o := range sum.Outcomes {
		rec.Passed = append(rec.Passed, record.Test{Package: o.Package, Test: o.Test, Tier: o.Tier})
	}
	err := store.Write(key, rec)
	if errors.Is(err, record.ErrNewerKept) {
		return cli.ExitOK
	}
	var found record.Found
	if err == nil {
		found, err = store.Find(key) // the record as it lies on disk
	}
	if err == nil && found.Status != record.Hit {
		err = fmt.Errorf("the record written is not recognised (%v)", found.Status)
	}
	if err != nil {
		v.RecordError = err.Error()
		return cli.ExitAttention
	}
	v.Recorded, v.RecordWritten = true, found.Record.Written.Format(time.RFC3339Nano)
	return cli.ExitOK
}

// reuse reports a verdict its pass record stands for: no test runs.
func (a *App) reuse(start time.Time, v *report.Verdict, rec record.Record, cache report.GoCache) int {
	v.Reused, v.Attempt, v.RecordWritten = true, rec.Attempt, rec.Written.Format(time.RFC3339Nano)
	outcomes := []run.Outcome{}
	for _, t := range rec.Passed {
		outcomes = append(outcomes, run.Outcome{Package: t.Package, Test: t.Test, Tier: t.Tier, Outcome: run.Pass})
	}
	run.SortOutcomes(outcomes)
	scope := fullScope()
	seed, seedSource, parallelism := a.seed()
	_ = a.Out.Start(report.Start{Type: "start", Version: command.Version, RunID: a.RunID, Command: a.Command,
		Scope: scope, Seed: seed, SeedSource: seedSource, Parallelism: parallelism, Selected: len(outcomes)})
	commit, fingerprint := v.Commit, rec.Fingerprint
	sum := report.Summary{Type: "summary", Version: command.Version, RunID: a.RunID, Scope: scope, Command: a.Command,
		Readings: readings.Readings{Commit: &commit, Fingerprint: &fingerprint}, Seed: seed, SeedSource: seedSource,
		Parallelism: parallelism, Timeout: a.timeout(), DurationMS: a.Now().Sub(start).Milliseconds(), GoCache: cache,
		Outcomes: outcomes, PlatformExcluded: []discover.Test{}, OutOfScope: []discover.Test{}, SwitchedOff: []run.SwitchedOff{},
		Verdict: v}
	code := sum.Count()
	a.Out.Summary(sum)
	return code
}

func fullScope() run.Scope { return run.Scope{Tiers: command.Tiers, Full: true, Named: []string{}} }

// words reads the private word list. Without it a verdict is no pass: the
// scan of the repository would stay switched off.
func (a *App) words() ([]byte, error) {
	path, _ := lookup(a.Env, testseal.WordsVar)
	hint := testseal.WordsVar + "=/path/to/the/word/list " + command.Rerun(a.Command[1:])
	if path == "" {
		return nil, cli.NewError(codeNoWords, testseal.WordsVar+" is not given (or empty): a verdict without the private word list is not a pass", hint, nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, cli.NewError(codeWordsUnreadable, "the word list named by "+testseal.WordsVar+" cannot be read: "+err.Error(), hint, nil)
	}
	return data, nil
}

// testEnv is what the tests see of the caller's environment through the
// sealing module's whitelist, but for TMPDIR (set afresh for every test
// program) and the word list's path (its content counts instead).
func (a *App) testEnv() map[string]string {
	env := map[string]string{}
	for _, kv := range testseal.Environ(func(k string) (string, bool) { return lookup(a.Env, k) }) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	delete(env, "TMPDIR")
	delete(env, testseal.WordsVar)
	return env
}

// goSettings asks go for the settings that change what gets built:
// GOVERSION, GOOS and GOARCH, then everything go env -changed lists (what
// the environment and go env -w change). They are asked with the caller's
// environment plus the pinned toolchain only — before anything the run
// sets afresh — in a directory of the run's own, so nothing of the working
// tree takes part. GOCACHE comes along for the summary; it is not a
// setting of the key.
func (a *App) goSettings(ctx context.Context, tmp string) ([]byte, report.GoCache, error) {
	g := gocmd.Go{Path: a.GoPath, Env: append(slices.Clone(a.Env), "GOTOOLCHAIN=local"), Dir: tmp}
	out, err := g.Output(ctx, "env", "-json", "GOVERSION", "GOOS", "GOARCH", "GOCACHE")
	if err != nil {
		return nil, report.GoCache{}, cli.NewError(codeGoEnv, err.Error(), "", nil)
	}
	var e struct{ GOVERSION, GOOS, GOARCH, GOCACHE string }
	if err := json.Unmarshal(out, &e); err != nil {
		return nil, report.GoCache{}, cli.NewError(codeGoEnv, fmt.Sprintf("go env output: %v", err), "", nil)
	}
	changed, err := g.Output(ctx, "env", "-changed", "-json")
	if err != nil {
		return nil, report.GoCache{}, cli.NewError(codeGoEnv, err.Error(), "", nil)
	}
	settings := fmt.Appendf(nil, "%s\n%s\n%s\n", e.GOVERSION, e.GOOS, e.GOARCH)
	return append(settings, changed...), a.goCache(e.GOCACHE), nil
}
