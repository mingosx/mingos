// Command mingos-install puts the root and itself where they can be run,
// registers the words install and uninstall, and takes them away again.
//
// This file only reads the outside world — arguments, environment, the
// working directory, the user — once, and hands it down.
package main

import (
	"os"

	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

func main() {
	cli.Main(contract.ProgramOf(installcontract.Name), func(o cli.Output) int {
		cwd, _ := os.Getwd()       // "": a relative --from is then looked for as it is
		self, _ := os.Executable() // "": then this is taken for no installed program
		return command.Run(o, command.Input{
			Args:     os.Args[1:],
			Base:     basedir.Read(os.Getenv),
			Cwd:      cwd,
			PathList: os.Getenv("PATH"),
			Shell:    os.Getenv("SHELL"),
			ZDotDir:  os.Getenv("ZDOTDIR"),
			PathKey:  "Environment", // not read: where Windows keeps it
			Euid:     os.Geteuid(),
			SudoUser: os.Getenv("SUDO_USER"),
			Child:    os.Environ(),
			Self:     self,
		})
	})
}
