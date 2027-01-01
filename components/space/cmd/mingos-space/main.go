package main

import (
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
		ctx := spacecontract.Context{Cwd: cwd, CwdErr: err, PathList: os.Getenv("PATH"), Env: os.Environ()}
		return command.Run(o, command.Input{Args: os.Args[1:], Context: ctx, Base: basedir.Read(os.Getenv)})
	})
}
