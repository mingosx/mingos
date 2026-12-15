// Command mingos-install puts the root and itself where they can be run,
// registers the words install and uninstall, and takes them away again.
//
// This file only reads the outside world — arguments, environment, the
// working directory, the build's own record of its source — once, and
// hands it down.
package main

import (
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// version is the installer's program version, carried by every output.
const version = "0.1.0"

func main() {
	command.Codes.Check()
	info, _ := debug.ReadBuildInfo()
	id := program.NewIdentity(version, info)
	var module string
	if info != nil {
		module = info.Main.Path
	}
	dispatch, env := contract.Take(os.Environ())
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "" // a relative --from is then refused, saying why
	}
	self, err := os.Executable()
	if err != nil {
		self = "" // a usage error's hint then names no command
	}
	cli.Main(func(v any) int { return command.Crash(id, os.Stdout, v) }, func() int {
		return command.Run(command.Input{
			Args: os.Args[1:],
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				XDGDataHome:  os.Getenv(basedir.VarXDGDataHome),
				XDGCacheHome: os.Getenv(basedir.VarXDGCacheHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
			},
			Cwd:       cwd,
			PathList:  os.Getenv("PATH"),
			Child:     env,
			Forwarded: dispatch.Present,
			Self:      self,
			Identity:  id,
			Module:    module,
			GOOS:      runtime.GOOS,
			GOARCH:    runtime.GOARCH,
			Clock:     install.Clock{Now: time.Now, Sleep: time.Sleep, After: time.After},
			Stdout:    os.Stdout,
			Stderr:    os.Stderr,
		})
	})
}
