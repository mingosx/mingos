package main

import (
	"crypto/rand"
	"os"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/components/space/internal/command"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

func main() {
	cli.Main(contract.ProgramOf(spacecontract.Name), func(o cli.Output) int {
		cwd, err := os.Getwd()
		input := command.Input{Context: spacecontract.Context{Cwd: cwd, PathList: os.Getenv("PATH"), Env: os.Environ()}, Base: basedir.Read(os.Getenv), Config: os.Getenv("XDG_CONFIG_HOME"), CwdErr: err, NewID: rand.Text}
		return input.Run(o, os.Args[1:])
	})
}
