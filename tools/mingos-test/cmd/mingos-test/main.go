// Command mingos-test runs the module's tests and reports every selected
// test's outcome.
//
// It is started as `go tool mingos-test`. The same program is also the
// -exec layer go test starts around each test program; the run tells it so
// through wrap.EnvConfig.
//
// This file only reads the outside world — arguments, environment,
// terminal, randomness, clock, where go and git are — once, and hands it
// down.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/app"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/report"
	"github.com/mingosx/mingos/tools/mingos-test/internal/wrap"
)

func main() {
	command.Codes.Check()
	if config, ok := os.LookupEnv(wrap.EnvConfig); ok {
		cli.Main(func(v any) int {
			fmt.Fprintf(os.Stderr, "mingos-test -exec: internal error: %v\n", v)
			return command.WrapFailed
		}, func() int {
			wd, err := os.Getwd()
			if err != nil {
				fmt.Fprintf(os.Stderr, "mingos-test -exec: working directory: %v\n", err)
				return command.WrapFailed
			}
			return wrap.Main(config, wd, os.Args[1:], os.Environ())
		})
		return
	}
	out := output()
	cli.Main(func(v any) int {
		_ = out.Error(cli.NewError("internal", fmt.Sprintf("mingos-test crashed: %v", v), "", nil))
		return command.ExitInternal
	}, func() int { return entry(out) })
}

// output picks the machine form or, when stdout is a terminal, the
// rendering for a person.
func output() report.Output {
	if !cli.IsTerminal(os.Stdout) {
		return report.NewMachine(os.Stdout)
	}
	// Colour is decided per stream: the stream a line is written to must
	// draw colour, NO_COLOR must be unset or empty, TERM must not be dumb.
	allowed := os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return &report.Human{Out: os.Stdout, Err: os.Stderr,
		ColorOut: allowed && cli.CanColor(os.Stdout),
		ColorErr: allowed && cli.CanColor(os.Stderr),
		Redraw:   os.Getenv("TERM") != "dumb" && cli.IsTerminal(os.Stderr)}
}

func entry(out report.Output) int {
	req, err := command.Parse(os.Args[1:])
	var usage *command.UsageError
	switch {
	case errors.As(err, &usage):
		return report.Delivered(cli.ExitUsage, out.Error(cli.NewError("usage", usage.Message, command.HelpHint, nil)))
	case req.Help:
		return printed(out.Help(command.Help(app.NotRecordedCodes)))
	case req.Version:
		return printed(out.Version(command.Version))
	}

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, cli.AbortSignals...)
	ctx, abort := context.WithCancel(context.Background())
	var aborted os.Signal
	cli.Go(func() {
		aborted = <-signals
		abort()
	})

	dir, err := os.Getwd()
	if err != nil {
		out.Error(cli.NewError("no_working_directory", err.Error(), "", nil))
		return command.ExitCannotRun
	}
	self, err := os.Executable()
	if err != nil {
		out.Error(cli.NewError("no_executable_path", err.Error(), "", nil))
		return command.ExitCannotRun
	}
	build, ok := debug.ReadBuildInfo()
	if !ok {
		build = &debug.BuildInfo{}
	}
	var random [16]byte
	_, _ = rand.Read(random[:]) // crypto/rand.Read never fails
	a := &app.App{
		Request:      req,
		Command:      append([]string{filepath.Base(os.Args[0])}, os.Args[1:]...),
		Env:          os.Environ(),
		Dir:          dir,
		TmpRoot:      os.TempDir(),
		GoPath:       lookPath("go"),
		GitPath:      lookPath("git"),
		Self:         self,
		SealPath:     reflect.TypeFor[testseal.Runner]().PkgPath(),
		Seed:         int64(binary.BigEndian.Uint32(random[:4]) >> 1), // short enough to read out and retype
		RunID:        hex.EncodeToString(random[8:]),
		Parallelism:  runtime.GOMAXPROCS(0),
		Now:          time.Now,
		Out:          out,
		EntryModule:  build.Main.Path,
		EntryPackage: build.Path,
		Cache: basedir.Env{
			Home:         os.Getenv(basedir.VarHome),
			XDGCacheHome: os.Getenv(basedir.VarXDGCacheHome),
			LocalAppData: os.Getenv(basedir.VarLocalAppData),
		},
	}
	code := a.Run(ctx)
	if ctx.Err() != nil {
		cli.ExitBySignal(aborted)
	}
	return code
}

// printed is the exit code of a read-only answer (help, version): 0, or
// the output failure code when stdout did not take it. Nothing can be
// reported: stdout is where a report would go, and stderr stays silent.
func printed(err error) int { return report.Delivered(cli.ExitOK, err) }

// lookPath finds a tool on PATH. exec.LookPath refuses a hit through a
// relative entry of PATH (empty, ".", or any relative directory), so the
// current directory never supplies a tool.
func lookPath(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}
