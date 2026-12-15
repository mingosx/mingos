package run

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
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
// tests that had not been decided are reported unprocessed.
func (r *Runner) Run(ctx context.Context, pkgs []discover.Package, sel Selection) (Result, error) {
	j := NewJudge(sel.Runnable)
	var res Result
	switch {
	case len(sel.Runnable) == 0:
	case ctx.Err() != nil: // stopped before it started: nothing runs
		j.Stop()
		res.Stopped = true
	default:
		plan, err := r.plan(pkgs, sel.Runnable)
		if err != nil {
			return res, err
		}
		if res, err = r.goTest(ctx, plan, j); err != nil {
			return res, err
		}
	}
	res.Outcomes = append(slices.Clone(sel.Decided), j.Outcomes()...)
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

// goTest runs go test over the plan and feeds its events to j.
func (r *Runner) goTest(ctx context.Context, p plan, j *Judge) (Result, error) {
	var res Result
	goTmp := filepath.Join(r.Tmp, "go")
	for _, d := range []string{p.config.Records, p.config.Tmp, goTmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return res, err
		}
	}
	configPath := filepath.Join(r.Tmp, "exec.json")
	if err := wrap.WriteConfig(configPath, p.config); err != nil {
		return res, err
	}
	self, err := quoteArg(r.Self)
	if err != nil {
		return res, err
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
		return res, err
	}
	proc.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return res, err
	}

	// stopping is set the moment the run is to stop — by the caller's
	// abort (the watcher below) or by a reader gone (the progress callback,
	// on this goroutine) — and read before each event, so the judge knows
	// which events came after the stop.
	var stopping atomic.Bool
	stopCtx, stop := context.WithCancel(ctx)
	defer stop()
	watched := make(chan struct{})
	finished := make(chan struct{})
	cli.Go(func() {
		defer close(watched)
		select {
		case <-stopCtx.Done():
			stopping.Store(true)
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

	j.TimedOut = func(importPath string) bool {
		// A wrapper writes its record before it exits, so before go
		// reports the package.
		recs, _ := wrap.ReadRecords(p.config.Records) // what can be read: an unreadable record names no timeout
		_, hit := recs.TimedOut[importPath]
		return hit
	}
	j.Progress = func(pr Progress) {
		if r.Progress(pr) != nil {
			stopping.Store(true)
			stop()
		}
	}
	pump(stdout, func(line []byte) {
		if stopping.Load() {
			j.Stop()
		}
		j.Event(line)
	})
	waitErr := cmd.Wait()
	close(finished)
	<-watched
	if stopping.Load() {
		j.Stop()
	}
	// -exec wrappers can outlive go (a stop reaches them as it reaches go):
	// each collects its test program's group and removes its start record
	// as it ends. The records are read once they all have, so no wrapper
	// writes while they are read and none is cut off between starting its
	// test program and recording it. On a normal ending they are gone
	// before go exits.
	wrappersGone := awaitGroupGone(cmd.Process.Pid)

	recs, err := wrap.ReadRecords(p.config.Records)
	for _, g := range recs.Running {
		_ = proc.Kill(g) // a wrapper died before collecting its test program
	}
	if err != nil {
		return res, err
	}
	res.Stopped = stopping.Load()
	res.RunnerOutput = strings.TrimSpace(stderr.String() + j.Stray())
	if res.RunnerOutput == "" && waitErr != nil && !j.Reported() {
		res.RunnerOutput = waitErr.Error()
	}
	if !wrappersGone {
		res.RunnerOutput = strings.TrimSpace(res.RunnerOutput + "\n" + fmt.Sprintf(
			"mingos-test: some -exec wrapper had not ended %v after go did; their records were read as they stood", groupGrace))
	}
	return res, nil
}

// groupGrace bounds the wait for the wrappers left in go's group to end;
// past it the records are read anyway (a record that vanishes while read
// counts as collected) and the summary says so.
const groupGrace = 5 * time.Second

// awaitGroupGone waits, bounded, until no process is left in the group led
// by pid, and reports whether that happened. It only looks, never signals.
func awaitGroupGone(pid int) bool {
	deadline := time.Now().Add(groupGrace)
	for !proc.GroupGone(pid) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// pump reads go test -json to its end, one line at a time. It reads whole
// lines (no line length limit), so a test printing a huge line cannot hide
// later events.
func pump(r io.Reader, line func([]byte)) {
	br := bufio.NewReader(r)
	for {
		l, err := br.ReadBytes('\n')
		if len(l) > 0 {
			line(l)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				line([]byte(fmt.Sprintf("reading go test output: %v\n", err)))
			}
			return
		}
	}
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
