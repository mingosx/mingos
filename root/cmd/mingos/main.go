// Command mingos is the root: it only forwards a word to the component
// that claims it, and describes itself.
//
// This file only reads the outside world — arguments, environment, the
// build's own record of its source — once, and hands it down.
package main

import (
	"os"
	"runtime/debug"

	"github.com/mingosx/mingos/root/internal/command"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// version is the root's program version, carried by every machine output.
const version = "0.1.0"

func main() {
	command.Codes.Check()
	info, _ := debug.ReadBuildInfo()
	id := command.NewIdentity(version, info)
	cli.Main(func(v any) int { return command.Crash(id, os.Stdout, v) }, func() int {
		return command.Run(command.Input{
			Args: os.Args[1:],
			Env:  os.Environ(),
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				XDGDataHome:  os.Getenv(basedir.VarXDGDataHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
			},
			Identity: id,
			Stdout:   os.Stdout,
			Stderr:   os.Stderr,
		})
	})
}
