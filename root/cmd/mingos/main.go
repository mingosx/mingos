// Command mingos is the root: it only forwards a word to the component
// that claims it, and describes itself.
//
// This file only reads the outside world — arguments, environment — once,
// and hands it down.
package main

import (
	"os"
	"runtime/debug"

	"github.com/mingosx/mingos/root/internal/command"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

func main() {
	cli.Main(command.Name, func(build *debug.BuildInfo) int {
		return command.Run(command.Input{
			Args: os.Args[1:],
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
			},
			Env:    os.Environ(),
			Build:  build,
			Stdout: os.Stdout,
			Stderr: os.Stderr,
		})
	})
}
