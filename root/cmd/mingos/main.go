// Command mingos is the root: it only forwards a word to the component
// that claims it, and describes itself.
//
// This file only reads the outside world — arguments, environment — once,
// and hands it down.
package main

import (
	"os"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/command"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

func main() {
	cli.Main(contract.Name, func(o cli.Output) int {
		return command.Run(o, command.Input{
			Args: os.Args[1:],
			Base: basedir.Env{
				Home:         os.Getenv(basedir.VarHome),
				LocalAppData: os.Getenv(basedir.VarLocalAppData),
				UserProfile:  os.Getenv(basedir.VarUserProfile),
			},
			Env: os.Environ(),
		})
	})
}
