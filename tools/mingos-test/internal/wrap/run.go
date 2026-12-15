package wrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/proc"
)

// Main is the -exec layer. wd is the wrapper's working directory, the
// source directory of the package go test runs; args are what go test
// passes: the test program followed by its flags; env is the wrapper's own
// environment.
// It returns the code to exit with; when the test program died of a signal
// (or the wrapper was aborted) it ends the wrapper by that signal instead.
func Main(configPath, wd string, args, env []string) int {
	w, err := prepare(configPath, wd, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mingos-test -exec: %v\n", err)
		return command.WrapFailed
	}
	end := w.run(env)
	_ = os.RemoveAll(w.tmp)
	if end.Signal != nil {
		cli.ExitBySignal(end.Signal)
	}
	return end.Code
}

type wrapper struct {
	cfg  Config
	pkg  Package
	args []string
	tmp  string // this test program's TMPDIR
}

func prepare(configPath, wd string, args []string) (*wrapper, error) {
	if len(args) == 0 {
		return nil, errors.New("no test program to run")
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config %s: %v", configPath, err)
	}
	key, err := RealDir(wd)
	if err != nil {
		return nil, err
	}
	pkg, ok := cfg.Packages[key]
	if !ok {
		return nil, fmt.Errorf("package directory %s is not in this run", wd)
	}
	tmp, err := os.MkdirTemp(cfg.Tmp, "t-")
	if err != nil {
		return nil, err
	}
	return &wrapper{cfg: cfg, pkg: pkg, args: args, tmp: tmp}, nil
}

// run starts the test program and waits for it, its time limit or an
// abort, whichever comes first; the program's process group is collected
// in every case.
func (w *wrapper) run(parent []string) proc.Status {
	env := testseal.Environ(func(k string) (string, bool) {
		if k == "TMPDIR" {
			return w.tmp, true
		}
		for i := len(parent) - 1; i >= 0; i-- {
			if name, v, _ := strings.Cut(parent[i], "="); name == k {
				return v, true
			}
		}
		return "", false
	})
	// go passes no -test.run (mingos-test gives it none); this one selects
	// exactly the package's selected tests.
	cmd := exec.Command(w.args[0], append(w.args[1:], "-test.run="+w.pkg.Run)...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr // stdin stays on the null device
	proc.Detach(cmd)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, cli.AbortSignals...)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "mingos-test -exec: start %s: %v\n", w.args[0], err)
		return proc.Status{Code: command.WrapFailed}
	}
	group := cmd.Process.Pid
	started := recordName("start")
	if err := writeRecord(w.cfg.Records, started, startRecord{Group: group}); err != nil {
		fmt.Fprintf(os.Stderr, "mingos-test -exec: record: %v\n", err)
	}
	defer func() {
		_ = proc.Kill(group) // whatever the program left running dies with it
		_ = os.Remove(filepath.Join(w.cfg.Records, started))
	}()

	done := make(chan struct{})
	cli.Go(func() { _ = cmd.Wait(); close(done) })
	timer := time.NewTimer(w.pkg.Limit)
	defer timer.Stop()
	select {
	case <-done:
		return proc.Ended(cmd)
	case <-timer.C:
		_ = proc.Kill(group)
		<-done
		w.recordTimeout()
		return proc.Status{Code: command.WrapTimeLimit}
	case sig := <-signals:
		_ = proc.Kill(group)
		<-done
		return proc.Status{Code: -1, Signal: sig}
	}
}

func (w *wrapper) recordTimeout() {
	fmt.Fprintf(os.Stderr, "mingos-test -exec: %s hit its time limit of %v; killed its whole process group\n", w.pkg.ImportPath, w.pkg.Limit)
	rec := timeoutRecord{ImportPath: w.pkg.ImportPath, Limit: w.pkg.Limit}
	if err := writeRecord(w.cfg.Records, recordName("timeout"), rec); err != nil {
		fmt.Fprintf(os.Stderr, "mingos-test -exec: record: %v\n", err)
	}
}
