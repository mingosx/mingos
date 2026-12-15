package run

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
	"github.com/mingosx/mingos/tools/mingos-test/internal/proc"
	"github.com/mingosx/mingos/tools/mingos-test/internal/wrap"
)

// Runner runs a Selection through go test.
type Runner struct {
	Go          gocmd.Go
	Self        string        // absolute path of this program: the -exec layer
	Tmp         string        // the run's own temporary directory; the caller removes it
	Seed        int64         // go test -shuffle seed
	Parallelism int           // go test -p and -parallel
	Timeout     time.Duration // per package; zero means the sum of the tier limits of its selected tests
	// Progress is told each test's end and each final outcome as soon as
	// they are known; an error (the reader went away) stops the run at a
	// safe point.
	Progress func(Progress) error
}

// Result is what a run produced.
type Result struct {
	Outcomes     []Outcome // one per selected test, sorted
	Stopped      bool      // the run was stopped before go test finished
	RunnerOutput string    // go's stderr and any non-event stdout, when there was some
}

// stopGrace is how long go gets to end after it is asked to.
const stopGrace = 5 * time.Second

// Run runs sel. Cancelling ctx stops the run at a safe point: go and every
// wrapper are asked to end, every test process group is collected, and the
// tests that had not finished are reported unprocessed.
func (r *Runner) Run(ctx context.Context, pkgs []discover.Package, sel Selection) (Result, error) {
	res := Result{Outcomes: slices.Clone(sel.Decided)}
	ev := newEvents(sel.Runnable)
	switch {
	case len(sel.Runnable) == 0:
	case ctx.Err() != nil: // stopped before it started: nothing runs
		ev.stopped.Store(true)
	default:
		plan, err := r.plan(pkgs, sel.Runnable)
		if err != nil {
			return res, err
		}
		if err := r.goTest(ctx, plan, ev); err != nil {
			return res, err
		}
	}
	res.Stopped, res.RunnerOutput = ev.stopped.Load(), ev.runnerOutput
	for _, t := range sel.Runnable {
		res.Outcomes = append(res.Outcomes, ev.outcome(t))
	}
	SortOutcomes(res.Outcomes)
	return res, nil
}

type plan struct {
	packages []string // import paths, sorted
	config   wrap.Config
	limit    time.Duration // the longest package limit
}

func (r *Runner) plan(pkgs []discover.Package, tests []discover.Test) (plan, error) {
	dirOf := map[string]string{}
	for _, p := range pkgs {
		dirOf[p.ImportPath] = p.Dir
	}
	names := map[string][]string{}
	limits := map[string]time.Duration{}
	for _, t := range tests {
		names[t.Package] = append(names[t.Package], regexp.QuoteMeta(t.Name))
		limits[t.Package] += command.TierLimits[t.Tier]
	}
	p := plan{config: wrap.Config{
		Records:  filepath.Join(r.Tmp, "records"),
		Tmp:      filepath.Join(r.Tmp, "tests"),
		Packages: map[string]wrap.Package{},
	}}
	for pkg, ns := range names {
		key, err := wrap.RealDir(dirOf[pkg])
		if err != nil {
			return p, err
		}
		limit := limits[pkg]
		if r.Timeout > 0 {
			limit = r.Timeout
		}
		p.config.Packages[key] = wrap.Package{ImportPath: pkg, Run: "^(" + strings.Join(ns, "|") + ")$", Limit: limit}
		p.packages = append(p.packages, pkg)
		p.limit = max(p.limit, limit)
	}
	slices.Sort(p.packages)
	return p, nil
}

// goTest runs go test over the plan and collects its events into ev.
func (r *Runner) goTest(ctx context.Context, p plan, ev *events) error {
	goTmp := filepath.Join(r.Tmp, "go")
	for _, d := range []string{p.config.Records, p.config.Tmp, goTmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	configPath := filepath.Join(r.Tmp, "exec.json")
	if err := wrap.WriteConfig(configPath, p.config); err != nil {
		return err
	}
	self, err := quoteArg(r.Self)
	if err != nil {
		return err
	}
	args := []string{"test", gocmd.NoVCSStamp, "-json", "-exec", self,
		"-shuffle=" + strconv.FormatInt(r.Seed, 10),
		"-p=" + strconv.Itoa(r.Parallelism),
		"-parallel=" + strconv.Itoa(r.Parallelism),
		// Go's own limit stays behind the wrapper's, so the wrapper's fires first.
		"-timeout=" + (p.limit + time.Minute).String(),
	}
	cmd := r.Go.Command(context.Background(), append(args, p.packages...)...)
	cmd.Env = append(slices.Clone(r.Go.Env), "TMPDIR="+goTmp, wrap.EnvConfig+"="+configPath)
	var stderr tail
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	proc.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}

	stopCtx, stop := context.WithCancel(ctx)
	defer stop()
	watched := make(chan struct{})
	finished := make(chan struct{})
	cli.Go(func() {
		defer close(watched)
		select {
		case <-stopCtx.Done():
			ev.stopped.Store(true)
			_ = proc.Terminate(cmd.Process.Pid)
			grace := time.NewTimer(stopGrace)
			defer grace.Stop()
			select {
			case <-grace.C:
				_ = proc.Kill(cmd.Process.Pid)
				<-finished
			case <-finished:
			}
		case <-finished:
		}
	})

	ev.records = p.config.Records
	ev.pump(stdout, func(p Progress) {
		if r.Progress(p) != nil {
			stop()
		}
	})
	waitErr := cmd.Wait()
	close(finished)
	<-watched

	recs, err := wrap.ReadRecords(p.config.Records)
	for _, g := range recs.Running {
		_ = proc.Kill(g) // a wrapper died before collecting its test program
	}
	if err != nil {
		return err
	}
	maps.Copy(ev.timedOut, recs.TimedOut)
	ev.runnerOutput = strings.TrimSpace(stderr.String() + ev.stray.String())
	if ev.runnerOutput == "" && waitErr != nil && !ev.sawPackage {
		ev.runnerOutput = waitErr.Error()
	}
	return nil
}

// quoteArg quotes a path for go's -exec, which splits on spaces and
// understands single and double quotes without escapes.
func quoteArg(s string) (string, error) {
	switch {
	case !strings.ContainsAny(s, " \t\n'\""):
		return s, nil
	case !strings.Contains(s, "'"):
		return "'" + s + "'", nil
	case !strings.Contains(s, `"`):
		return `"` + s + `"`, nil
	}
	return "", fmt.Errorf("the path of this program %q holds both quote characters; go test -exec cannot take it", s)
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

type testState struct {
	ran        bool
	subSkipped bool
	final      string   // pass, fail or skip; empty while it has none
	decided    *Outcome // fixed when its package ended
	out        tail
}

type pkgState struct {
	failed      bool
	buildFailed bool
	out         tail
}

type events struct {
	tests        map[[2]string]*testState
	tiers        map[[2]string]int   // of the selected tests
	selected     map[string][]string // package → its selected tests
	records      string              // the wrappers' record directory
	pkgs         map[string]*pkgState
	timedOut     map[string]time.Duration
	stopped      atomic.Bool // written by the stop watcher while events are read
	sawPackage   bool
	stray        tail
	runnerOutput string
}

func newEvents(selected []discover.Test) *events {
	e := &events{tests: map[[2]string]*testState{}, tiers: map[[2]string]int{}, selected: map[string][]string{},
		pkgs: map[string]*pkgState{}, timedOut: map[string]time.Duration{}}
	for _, t := range selected {
		e.tiers[[2]string{t.Package, t.Name}] = t.Tier
		e.selected[t.Package] = append(e.selected[t.Package], t.Name)
	}
	return e
}

func (e *events) test(pkg, name string) *testState {
	k := [2]string{pkg, name}
	if e.tests[k] == nil {
		e.tests[k] = &testState{}
	}
	return e.tests[k]
}

func (e *events) pkg(path string) *pkgState {
	path, _, _ = strings.Cut(path, " ") // "p [p.test]" on build lines
	if e.pkgs[path] == nil {
		e.pkgs[path] = &pkgState{}
	}
	return e.pkgs[path]
}

// pump reads go test -json to its end. It reads whole lines (no line
// length limit), so a test printing a huge line cannot hide later events.
func (e *events) pump(r io.Reader, progress func(Progress)) {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			var ev event
			if json.Unmarshal(line, &ev) != nil || ev.Action == "" {
				e.stray.Write(line)
			} else {
				e.handle(ev, progress)
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				fmt.Fprintf(&e.stray, "reading go test output: %v\n", err)
			}
			return
		}
	}
}

func (e *events) handle(ev event, progress func(Progress)) {
	if ev.Test == "" {
		e.handlePackage(ev, progress)
		return
	}
	top, _, isSub := strings.Cut(ev.Test, "/")
	st := e.test(ev.Package, top)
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
		progress(Progress{Stage: StageTestEnded, GoResult: ev.Action,
			Outcome: Outcome{Package: ev.Package, Test: top, Tier: e.tiers[[2]string{ev.Package, top}]}})
	}
}

func (e *events) handlePackage(ev event, progress func(Progress)) {
	path := ev.Package
	if path == "" {
		path = ev.ImportPath
	}
	p := e.pkg(path)
	e.sawPackage = true
	switch ev.Action {
	case "output", "build-output":
		p.out.WriteString(ev.Output)
	case "build-fail":
		p.failed, p.buildFailed = true, true
	case "fail", "pass", "skip":
		// The package has ended in go test. This is the one moment its
		// tests' outcomes are decided, all at once and for good: what
		// go test said about each test before is only a step on the way
		// (the process can still fail afterwards). A package that ends
		// because the run was stopped tells nothing about its tests.
		p.failed = p.failed || ev.Action == "fail"
		p.buildFailed = p.buildFailed || ev.FailedBuild != ""
		if p.failed {
			e.readTimeouts()
		}
		stopped := e.stopped.Load()
		for _, name := range e.selected[path] {
			o := e.decide(discover.Test{Package: path, Name: name, Tier: e.tiers[[2]string{path, name}]}, stopped)
			e.test(path, name).decided = &o
			progress(Progress{Stage: StageDecided, Outcome: o})
		}
	}
}

// readTimeouts picks up the time-limit records the wrappers wrote so far;
// a wrapper writes its record before it exits, so before go reports the
// package.
func (e *events) readTimeouts() {
	if recs, err := wrap.ReadRecords(e.records); err == nil {
		maps.Copy(e.timedOut, recs.TimedOut)
	}
}

// failExplained reports whether a test of the package itself failed or
// was cut off, which accounts for its package failing.
func (e *events) failExplained(pkg string) bool {
	return e.any(pkg, func(st *testState) bool { return st.final == "fail" || (st.ran && st.final == "") })
}

// cutOff reports whether a test of the package was running when its
// process ended, so a time limit hit the package inside that test.
func (e *events) cutOff(pkg string) bool {
	return e.any(pkg, func(st *testState) bool { return st.ran && st.final == "" })
}

func (e *events) any(pkg string, f func(*testState) bool) bool {
	for _, name := range e.selected[pkg] {
		if f(e.test(pkg, name)) {
			return true
		}
	}
	return false
}

// judge maps what go test showed about one top-level test of a package
// that has ended onto an outcome.
func (e *events) judge(pkg string, st *testState) (string, string) {
	p := e.pkg(pkg)
	_, timedOut := e.timedOut[pkg]
	switch {
	case st.final == "fail":
		return Fail, ReasonFailed
	case st.final != "" && timedOut && !e.cutOff(pkg):
		return Fail, ReasonTimeout // its process hung outside any test, until the package's limit
	case st.final != "" && p.failed && !p.buildFailed && !e.failExplained(pkg):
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

// decide fixes a test's outcome when its package ends.
func (e *events) decide(t discover.Test, stopped bool) Outcome {
	st := e.test(t.Package, t.Name)
	o, reason := Unprocessed, ReasonStopped
	if !stopped {
		o, reason = e.judge(t.Package, st)
	}
	return e.withOutput(t, st, o, reason)
}

// outcome is a test's outcome for the summary: the one decided when its
// package ended. A test whose package never ended in go test (the run was
// stopped, or go ended without reporting it) has no outcome to show: it is
// unprocessed, whatever go test said about it on the way.
func (e *events) outcome(t discover.Test) Outcome {
	st := e.test(t.Package, t.Name)
	if st.decided != nil {
		return *st.decided
	}
	reason := ReasonNotStarted
	switch {
	case e.stopped.Load():
		reason = ReasonStopped
	case st.ran:
		reason = ReasonNoResult
	}
	return e.withOutput(t, st, Unprocessed, reason)
}

func (e *events) withOutput(t discover.Test, st *testState, o, reason string) Outcome {
	out := Outcome{Package: t.Package, Test: t.Name, Tier: t.Tier, Outcome: o, Reason: reason}
	if o != Pass {
		out.Output = st.out.String()
		if out.Output == "" {
			out.Output = e.pkg(t.Package).out.String()
		}
	}
	return out
}

// tail keeps the last tailSize bytes written to it.
type tail struct{ b []byte }

const tailSize = 4 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > tailSize {
		t.b = t.b[len(t.b)-tailSize:]
	}
	return len(p), nil
}

func (t *tail) WriteString(s string) { _, _ = t.Write([]byte(s)) }

func (t *tail) String() string { return string(t.b) }
