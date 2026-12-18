// Command mingos-release builds a release of mingos into a release
// directory — the development machine's fixed one, or the release
// workflow's — and carries out the release workflow's steps that talk to
// GitHub: the gate, the draft, its publishing. It is started as `go tool
// mingos-release` in the module.
//
// This file only reads the outside world — arguments, environment, the
// working directory, where git, go and gh are, the build's own record of
// its source — once, and hands it down.
package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-release/internal/command"
	"github.com/mingosx/mingos/tools/mingos-release/internal/guard"
)

// version is the tool's program version, carried by every output.
const version = "0.1.0"

func main() {
	command.Codes.Check()
	id := identity()
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, cli.AbortSignals...)
	ctx, abort := context.WithCancel(context.Background())
	var aborted os.Signal
	cli.Go(func() {
		aborted = <-signals
		abort()
	})
	cli.Main(func(v any) int { return command.Crash(id, os.Stdout, v) }, func() int {
		cwd, err := os.Getwd()
		if err != nil {
			cwd = "" // git then runs in the process's directory and says what is wrong
		}
		code := command.Run(ctx, command.Input{
			Args:       os.Args[1:],
			Identity:   id,
			Env:        os.Environ(),
			WordsFile:  os.Getenv(command.VarWords),
			TokenGiven: os.Getenv(command.VarToken) != "",
			Run: guard.Run{
				Actor: os.Getenv(command.VarActor),
				Ref:   os.Getenv(command.VarRef),
				SHA:   os.Getenv(command.VarSHA),
			},
			OutputFile: os.Getenv(command.VarOutput),
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				XDGCacheHome: os.Getenv(basedir.VarXDGCacheHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
			},
			Cwd:     cwd,
			TmpRoot: os.TempDir(),
			Git:     lookPath("git"),
			Go:      lookPath("go"),
			GH:      lookPath("gh"),
			GOOS:    runtime.GOOS,
			GOARCH:  runtime.GOARCH,
			Stdout:  os.Stdout,
			Stderr:  os.Stderr,
		})
		if ctx.Err() != nil {
			cli.ExitBySignal(aborted)
		}
		return code
	})
}

// identity is the tool's version and what the build recorded about its
// source.
func identity() command.Identity {
	id := command.Identity{Program: command.Name, Version: version}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return id
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			id.Commit = s.Value
		case "vcs.modified":
			modified := s.Value == "true"
			id.Modified = &modified
		}
	}
	return id
}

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
