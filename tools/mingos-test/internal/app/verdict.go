package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	codeNoExecutable      = "no_executable_path"
)

// copyLimit bounds taking the candidate's content out into a copy and
// making the copy's repository.
const copyLimit = 5 * time.Minute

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
	j, err := a.judgement(ctx, tmp)
	if err != nil {
		return a.fail(ctx, err)
	}
	found, err := j.store.Find(j.key)
	if err != nil {
		return a.fail(ctx, cli.NewError(codeRecordsUnreadable, "the pass record cannot be read: "+err.Error(),
			"make the records directory "+j.store.Dir+" readable, or remove what blocks it", nil))
	}
	c := j.candidate
	v := &report.Verdict{Commit: c.Commit, Tree: c.Tree, Attempt: 1, Records: j.records}
	switch found.Status {
	case record.Hit:
		return a.reuse(start, v, found.Record, j)
	case record.Expired:
		v.RerunReason, v.Attempt = rerunExpired, found.Record.Attempt+1
	case record.Broken:
		v.RerunReason = rerunBroken
	case record.Newer:
		v.RerunReason = rerunTooNew
	case record.Missing:
	}

	copyDir := filepath.Join(tmp, "copy")
	if err := candidate.Copy(ctx, j.git, c, copyDir, copyLimit); err != nil {
		return a.fail(ctx, err)
	}
	copyGit := candidate.CopyEnv(a.Env, copyDir)
	sum, code, err := a.test(ctx, tmp, start, trial{dir: filepath.Join(copyDir, filepath.FromSlash(c.Module)), scope: fullScope(),
		read: func(ctx context.Context, root string) readings.Readings {
			return readings.Committed(ctx, readings.Git{Path: a.GitPath, Env: copyGit, Dir: root}, c.Commit)
		}})
	if err != nil {
		return a.fail(ctx, err)
	}
	sum.Verdict = v
	sum.ModuleRoot = j.moduleRoot() // the copy it ran in is gone by the time anyone reads this
	if code == cli.ExitOK && len(sum.SwitchedOff) > 0 {
		code = cli.ExitAttention // tests left out behind a switch: not a pass
	}
	if code == cli.ExitOK && ctx.Err() == nil {
		code = a.record(&sum, j.store, j.key)
	}
	return report.Delivered(code, a.Out.Summary(sum))
}

// judgement is what a verdict is about: the commit, the key of its pass
// record and where the records are.
type judgement struct {
	git       candidate.Git // git in the caller's repository
	candidate candidate.Candidate
	key       record.Key
	store     record.Store
	records   report.RecordsDir
	cache     report.GoCache
}

// moduleRoot is the judged module's directory in the clean checkout of the
// candidate the verdict was asked in: the content the tests ran on.
func (j judgement) moduleRoot() string {
	return filepath.Join(j.candidate.Top, filepath.FromSlash(j.candidate.Module))
}

// judgement gathers everything the key depends on, cheapest first; an
// error means nothing can be judged.
func (a *App) judgement(ctx context.Context, tmp string) (judgement, error) {
	var j judgement
	switch {
	case a.GoPath == "":
		return j, cli.NewError(codeNoGo, "go is not on PATH", "put the directory holding the go binary on PATH", nil)
	case a.GitPath == "":
		return j, cli.NewError(codeNoGit, "git is not on PATH; a verdict takes the commit out of the repository with it",
			"put the directory holding the git binary on PATH", nil)
	}
	words, err := a.words()
	if err != nil {
		return j, err
	}
	j.git = candidate.Git{Path: a.GitPath, Env: a.Env}
	if j.candidate, err = candidate.Resolve(ctx, j.git, a.Dir, a.Request.Commit); err != nil {
		return j, err
	}
	if err := candidate.AtCandidate(ctx, j.git, j.candidate); err != nil {
		return j, err
	}
	sources, err := a.entrySources(ctx, tmp, j.candidate)
	if err != nil {
		return j, err
	}
	if err := candidate.SameAsCommit(ctx, j.git, j.candidate, sources); err != nil {
		return j, err
	}
	entry, err := fileSum(a.Self)
	if err != nil {
		return j, cli.NewError(codeNoExecutable, "reading this program to fingerprint it: "+err.Error(), "", nil)
	}
	base, err := basedir.Cache(a.Cache)
	if err != nil {
		return j, cli.NewError(codeNoCacheBase, "no cache base directory for the pass records: "+err.Error(),
			"set "+basedir.VarHome+" (or, on Unix, "+basedir.VarXDGCacheHome+"; on Windows "+basedir.VarLocalAppData+") to an absolute path", nil)
	}
	goEnv, cache, err := a.goSettings(ctx, tmp)
	if err != nil {
		return j, err
	}
	j.key = record.Key{Tree: j.candidate.Tree, Dir: j.candidate.Module, Entry: entry, GoEnv: goEnv, Env: a.testEnv(), WordsGiven: true, Words: words}
	j.store = record.Store{Dir: record.Dir(base.Path), Now: a.Now}
	j.records = report.RecordsDir{Path: j.store.Dir, Source: base.Source, Ignored: base.Ignored}
	j.cache = cache
	return j, nil
}

// record writes the pass record of a verdict that passed and says so in
// its summary; the exit code stays 0 unless the record could not be
// written. A record in a newer format in its place is left alone.
func (a *App) record(sum *report.Summary, store record.Store, key record.Key) int {
	v := sum.Verdict
	rec := record.Record{Attempt: v.Attempt, Run: record.Run{Seed: sum.Seed, Parallelism: sum.Parallelism}}
	if sum.Fingerprint != nil {
		rec.Run.Fingerprint = *sum.Fingerprint
	}
	for _, o := range sum.Outcomes {
		rec.Run.Passed = append(rec.Run.Passed, record.Test{Package: o.Package, Test: o.Test, Tier: o.Tier})
	}
	for _, t := range sum.PlatformExcluded {
		rec.Run.PlatformExcluded = append(rec.Run.PlatformExcluded, record.Test{Package: t.Package, Test: t.Name, Tier: t.Tier})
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

// reuse reports a verdict its pass record stands for: no test runs. What
// the summary says of the run — seed, parallelism, outcomes, the tests
// excluded on this system, the fingerprint — is what the recorded run
// observed; only the duration is this verdict's own.
func (a *App) reuse(start time.Time, v *report.Verdict, rec record.Record, j judgement) int {
	v.Reused, v.Attempt, v.RecordWritten = true, rec.Attempt, rec.Written.Format(time.RFC3339Nano)
	outcomes := []run.Outcome{}
	for _, t := range rec.Run.Passed {
		outcomes = append(outcomes, run.Outcome{Package: t.Package, Test: t.Test, Tier: t.Tier, Outcome: run.Pass})
	}
	run.SortOutcomes(outcomes)
	excluded := []discover.Test{}
	for _, t := range rec.Run.PlatformExcluded {
		excluded = append(excluded, discover.Test{Package: t.Package, Name: t.Test, Tier: t.Tier})
	}
	scope, seed, parallelism := fullScope(), rec.Run.Seed, rec.Run.Parallelism
	_ = a.Out.Start(report.Start{Type: "start", Version: command.Version, RunID: a.RunID, Command: a.Command,
		Scope: scope, Seed: seed, SeedSource: seedFromRecord, Parallelism: parallelism, Selected: len(outcomes)})
	commit := v.Commit
	reads := readings.Readings{Commit: &commit, Unavailable: map[string]string{}}
	if fp := rec.Run.Fingerprint; fp != "" {
		reads.Fingerprint = &fp
	} else {
		reads.Unavailable["fingerprint"] = "the recorded run had none"
	}
	sum := report.Summary{Type: "summary", Version: command.Version, RunID: a.RunID, Scope: scope, Command: a.Command,
		ModuleRoot: j.moduleRoot(), Readings: reads, Seed: seed, SeedSource: seedFromRecord,
		Parallelism: parallelism, Timeout: a.timeout(), DurationMS: a.Now().Sub(start).Milliseconds(), GoCache: j.cache,
		Outcomes: outcomes, PlatformExcluded: excluded, OutOfScope: []discover.Test{}, SwitchedOff: []run.SwitchedOff{},
		Verdict: v}
	code := sum.Count()
	return report.Delivered(code, a.Out.Summary(sum))
}

// entrySources lists the files go built into this program from the
// judged module's checkout: when the program's main module is the judged
// module, every file go builds of each package of that module in the
// program's dependencies, and the module's go.mod and go.sum. When it is
// another module (or the program carries no build information), its rules
// come from elsewhere and nothing here can tell them apart: nil.
func (a *App) entrySources(ctx context.Context, tmp string, c candidate.Candidate) ([]string, error) {
	if a.EntryModule == "" || a.EntryPackage == "" {
		return nil, nil
	}
	dir := filepath.Join(c.Top, filepath.FromSlash(c.Module))
	g := gocmd.Go{Path: a.GoPath, Env: append(slices.Clone(a.Env), "GOTOOLCHAIN=local"), Dir: dir}
	out, err := g.Output(ctx, "mod", "edit", "-json")
	if err != nil {
		return nil, cli.NewError(codeGoEnv, err.Error(), "", nil)
	}
	var mod struct{ Module struct{ Path string } }
	if err := json.Unmarshal(out, &mod); err != nil {
		return nil, cli.NewError(codeGoEnv, fmt.Sprintf("go mod edit -json output: %v", err), "", nil)
	}
	if mod.Module.Path != a.EntryModule {
		return nil, nil
	}
	out, err = g.Output(ctx, "list", gocmd.NoVCSStamp, "-deps", "-json="+strings.Join(builtFileLists, ",")+",Dir,Module", a.EntryPackage)
	if err != nil {
		return nil, cli.NewError(codeGoEnv, err.Error(), "", nil)
	}
	files := []string{filepath.Join(dir, "go.mod")}
	if _, err := os.Lstat(filepath.Join(dir, "go.sum")); err == nil {
		files = append(files, filepath.Join(dir, "go.sum"))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p map[string]json.RawMessage
		if err := dec.Decode(&p); err != nil {
			return nil, cli.NewError(codeGoEnv, fmt.Sprintf("go list output: %v", err), "", nil)
		}
		var pkgDir string
		var m struct {
			Path string
			Main bool
		}
		_ = json.Unmarshal(p["Dir"], &pkgDir)
		_ = json.Unmarshal(p["Module"], &m)
		if !m.Main || m.Path != a.EntryModule {
			continue
		}
		for _, list := range builtFileLists {
			var names []string
			_ = json.Unmarshal(p[list], &names)
			for _, n := range names {
				files = append(files, filepath.Join(pkgDir, n))
			}
		}
	}
	return files, nil
}

// builtFileLists are the fields of go list naming the files go builds
// into a package, relative to its directory.
var builtFileLists = []string{"GoFiles", "CgoFiles", "CFiles", "CXXFiles", "MFiles", "HFiles", "FFiles", "SFiles",
	"SwigFiles", "SwigCXXFiles", "SysoFiles", "EmbedFiles"}

// seedFromRecord is the seed source of a run or verdict a record stands
// for: the seed of the recorded run.
const seedFromRecord = report.SeedFromRecord

// fileSum fingerprints a file by its content.
func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func fullScope() run.Scope { return run.Scope{Tiers: command.Tiers, Full: true, Named: []string{}} }

// words reads the private word list. Without it a verdict is no pass: the
// scan of the repository would stay switched off.
func (a *App) words() ([]byte, error) {
	given, data, err := a.wordList()
	hint := testseal.WordsVar + "=/path/to/the/word/list " + command.Rerun(a.Command[1:])
	switch {
	case !given:
		return nil, cli.NewError(codeNoWords, testseal.WordsVar+" is not given (or empty): a verdict without the private word list is not a pass", hint, nil)
	case err != nil:
		return nil, cli.NewError(codeWordsUnreadable, "the word list named by "+testseal.WordsVar+" cannot be read: "+err.Error(), hint, nil)
	}
	return data, nil
}

// wordList reads the private word list: given says its variable holds a
// path (not empty), data is the content read there.
func (a *App) wordList() (given bool, data []byte, err error) {
	path, _ := lookup(a.Env, testseal.WordsVar)
	if path == "" {
		return false, nil, nil
	}
	data, err = os.ReadFile(path)
	return true, data, err
}

// testEnv is what the tests see of the caller's environment through the
// sealing module, but for the temporary-directory variables (set afresh for
// every test program) and the word list's path (its content counts
// instead).
func (a *App) testEnv() map[string]string {
	env := map[string]string{}
	for _, kv := range testseal.EnvironFor(runtime.GOOS, "", testseal.Lookup(runtime.GOOS, a.Env)) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	for _, k := range testseal.TempVars(runtime.GOOS) {
		delete(env, k)
	}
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
