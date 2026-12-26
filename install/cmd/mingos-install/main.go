// Command mingos-install puts the root and itself where they can be run,
// registers the words install and uninstall, and takes them away again.
//
// This file only reads the outside world — arguments, environment, the
// working directory — once, and hands it down.
package main

import (
	"os"
	"runtime/debug"

	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

func main() {
	cli.Main(program.Name, func(build *debug.BuildInfo) int {
		_, env := contract.Take(os.Environ())
		cwd, _ := os.Getwd()       // "": a relative --from is then refused, saying why
		self, _ := os.Executable() // "": then this is taken for no installed program
		return command.Run(command.Input{
			Args: os.Args[1:],
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
			},
			Cwd:      cwd,
			PathList: os.Getenv("PATH"),
			Child:    env,
			Self:     self,
			Build:    build,
			Stdout:   os.Stdout,
			Stderr:   os.Stderr,
		})
	})
}
