// Package app is one run of mingos-test from a parsed command line to its
// exit code: find the Go module and its build cache, discover and check the
// tests, select them, run them, take the readings and report.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
	"github.com/mingosx/mingos/tools/mingos-test/internal/readings"
	"github.com/mingosx/mingos/tools/mingos-test/internal/report"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// App holds everything the entry read from the outside world, once.
type App struct {
	Request     command.Request
	Command     []string // the command line, for the readings
	Env         []string // the entry's environment
	Dir         string   // working directory
	TmpRoot     string   // where the run's temporary directory goes
	GoPath      string   // the go binary; empty when not on PATH
	GitPath     string   // the git binary; empty when not on PATH
	Self        string   // this program, used as go test's -exec layer
	SealPath    string   // import path of the sealing module
	Seed        int64    // random seed, used unless --seed gives one
	RunID       string
	Parallelism int
	Now         func() time.Time
	Out         report.Output
}

// Error codes of a run that cannot start.
const (
	codeNoGo        = "go_not_found"
	codeGoEnv       = "go_env_failed"
	codeNoCache     = "no_build_cache"
	codeNotInModule = "not_in_module"
	codeSealGate    = "seal_gate"
	codeTmp         = "temporary_directory"
	codeAborted     = "aborted"
	codeRun         = "run_failed"
)

// Run performs the run and returns its exit code. ctx is cancelled when
// the caller aborts; the run then stops at a safe point and Run still
// reports and cleans up before returning.
func (a *App) Run(ctx context.Context) int {
	start := a.Now()
	tmp, err := os.MkdirTemp(a.TmpRoot, "mingos-test-")
	if err != nil {
		return a.fail(ctx, cli.NewError(codeTmp, err.Error(), "", nil))
	}
	defer removeAll(tmp)

	pre, err := a.prepare(ctx, tmp)
	if err != nil {
		return a.fail(ctx, err)
	}
	scope := a.scope()
	sel := run.Select(pre.packages, scope, func(variable string) bool {
		v, _ := lookup(a.Env, variable) // an empty value counts as not given
		return v != ""
	})
	reads := readings.Read(ctx, readings.Git{Path: a.GitPath, Env: append(slices.Clone(a.Env), "GIT_OPTIONAL_LOCKS=0"), Dir: pre.root})
	// A replay (--seed given) runs serially, so the order it reproduces is
	// not disturbed by tests running side by side.
	seed, seedSource, parallelism := a.Seed, "random", a.Parallelism
	if a.Request.SeedGiven {
		seed, seedSource, parallelism = a.Request.Seed, "--seed", 1
	}
	startErr := a.Out.Start(report.Start{Type: "start", Version: command.Version, RunID: a.RunID, Command: a.Command,
		Scope: scope, Seed: seed, SeedSource: seedSource, Parallelism: parallelism, Selected: len(sel.Runnable) + len(sel.Decided)})
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	if startErr != nil {
		stop() // nobody reads: start nothing
	}
	r := run.Runner{Go: pre.goChild, Self: a.Self, Tmp: tmp, Seed: seed, Parallelism: parallelism, Timeout: a.Request.Timeout,
		Progress: func(p run.Progress) error { return a.Out.Progress(report.Progress{Type: "progress", Progress: p}) }}
	res, err := r.Run(runCtx, pre.packages, sel)
	if err != nil {
		return a.fail(ctx, cli.NewError(codeRun, err.Error(), "", nil))
	}
	run.SortTests(sel.OutOfScope)
	run.SortTests(sel.PlatformExcluded)
	run.SortSwitchedOff(sel.SwitchedOff)
	sum := report.Summary{Type: "summary", Version: command.Version, RunID: a.RunID, Scope: scope, Command: a.Command,
		ModuleRoot: pre.root, Readings: reads, Seed: seed, SeedSource: seedSource, Parallelism: parallelism,
		Timeout: a.timeout(), DurationMS: a.Now().Sub(start).Milliseconds(), GoCache: pre.cache,
		Outcomes: nonNil(res.Outcomes), PlatformExcluded: nonNil(sel.PlatformExcluded), OutOfScope: nonNil(sel.OutOfScope),
		SwitchedOff: nonNil(sel.SwitchedOff),
		Stopped:     res.Stopped, RunnerOutput: res.RunnerOutput}
	code := sum.Count()
	a.Out.Summary(sum)
	return code
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (a *App) scope() run.Scope {
	s := run.Scope{Tiers: command.DefaultTiers, Full: a.Request.Full, Named: nonNil(a.Request.Names)}
	if s.Full {
		s.Tiers = command.Tiers
	}
	return s
}

func (a *App) timeout() report.Timeout {
	if a.Request.TimeoutGiven {
		return report.Timeout{Source: "--timeout", Package: a.Request.Timeout.String()}
	}
	t := report.Timeout{Source: "tier_limits", Tiers: map[int]string{}}
	for tier, d := range command.TierLimits {
		t.Tiers[tier] = d.String()
	}
	return t
}

// fail reports an error object. A run the caller aborted says so instead of
// blaming whatever the abort interrupted.
func (a *App) fail(ctx context.Context, err error) int {
	if ctx.Err() != nil {
		err = cli.NewError(codeAborted, "aborted before any test ran", "", nil)
	}
	var e *cli.Error
	if !errors.As(err, &e) {
		e = cli.NewError(codeRun, err.Error(), "", nil)
	}
	a.Out.Error(e)
	return command.ExitCannotRun
}

type prepared struct {
	root     string
	cache    report.GoCache
	goChild  gocmd.Go
	packages []discover.Package
}

// prepare finds the module and its build cache, discovers the tests and
// checks every test package goes through the sealing module.
func (a *App) prepare(ctx context.Context, tmp string) (prepared, error) {
	var p prepared
	if a.GoPath == "" {
		return p, cli.NewError(codeNoGo, "go is not on PATH", "put the directory holding the go binary on PATH", nil)
	}
	goTmp := filepath.Join(tmp, "go")
	if err := os.Mkdir(goTmp, 0o700); err != nil {
		return p, cli.NewError(codeTmp, err.Error(), "", nil)
	}
	// Every go child gets the caller's own environment, home included,
	// exactly as when the caller runs go: Go reads its own settings and
	// keeps its build cache where it always does. A Go run with no module
	// cache (no home, no GOPATH, no GOMODCACHE) takes every directory for
	// the immutable module cache and serves stale listings from its build
	// cache once the code changes: so the go children are not cut off from
	// the home, and without one they get a module cache below. Only the local
	// toolchain is pinned, and Go's temporary files go into the run's own
	// directory. The test processes never see this home: the -exec layer
	// gives them the sealed one.
	goEnv := append(slices.Clone(a.Env), "GOTOOLCHAIN=local", "TMPDIR="+goTmp)
	asked := gocmd.Go{Path: a.GoPath, Env: goEnv, Dir: a.Dir}
	out, err := asked.Output(ctx, "env", "-json", "GOCACHE", "GOMOD", "GOMODCACHE")
	if err != nil {
		return p, cli.NewError(codeGoEnv, err.Error(), "", nil)
	}
	var goenv struct{ GOCACHE, GOMOD, GOMODCACHE string }
	if err := json.Unmarshal(out, &goenv); err != nil {
		return p, cli.NewError(codeGoEnv, fmt.Sprintf("go env output: %v", err), "", nil)
	}
	if goenv.GOMOD == "" || goenv.GOMOD == os.DevNull {
		return p, cli.NewError(codeNotInModule, a.Dir+" is not inside a Go module", "run it inside the module whose tests you want", nil)
	}
	if goenv.GOCACHE == "" || goenv.GOCACHE == "off" {
		return p, cli.NewError(codeNoCache, "Go has no build cache here (GOCACHE "+fmt.Sprintf("%q", goenv.GOCACHE)+"); without a home directory Go needs GOCACHE",
			"GOCACHE=/path/to/a/cache/directory "+command.Rerun(a.Command[1:]), nil)
	}
	p.root = filepath.Dir(goenv.GOMOD)
	p.cache = report.GoCache{Path: goenv.GOCACHE, Source: "go env"}
	if v, ok := lookup(a.Env, "GOCACHE"); ok && v != "" {
		p.cache.Source = "GOCACHE"
	}
	if goenv.GOMODCACHE == "" {
		// No home and no GOPATH: without a module cache Go takes every
		// directory for the immutable module cache and serves stale
		// listings and builds from GOCACHE once the code changes. The run
		// gives it one of its own, removed with the run's directory.
		goEnv = append(goEnv, "GOMODCACHE="+filepath.Join(tmp, "modcache"))
	}
	p.goChild = gocmd.Go{Path: a.GoPath, Env: goEnv, Dir: p.root}
	p.packages, err = discover.Load(ctx, p.goChild, p.root, a.SealPath, command.Tiers)
	if err != nil {
		return p, err
	}
	var unsealed []string
	for _, pkg := range p.packages {
		// A package that does not parse cannot build, so nothing in it runs.
		if len(pkg.Tests) > 0 && !pkg.Sealed && len(pkg.Unparsable) == 0 {
			unsealed = append(unsealed, pkg.ImportPath)
		}
	}
	if len(unsealed) > 0 {
		return p, cli.NewError(codeSealGate,
			"test packages without a TestMain that calls "+a.SealPath+".Main or .Run, so no test runs: "+strings.Join(unsealed, ", "),
			"add to each: func TestMain(m *testing.M) { testseal.Main(m) }", unsealed)
	}
	return p, nil
}

// removeAll removes the run's directory, module cache included: Go makes
// the module cache's directories read-only, so they are made writable
// first.
func removeAll(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

func lookup(env []string, key string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}
