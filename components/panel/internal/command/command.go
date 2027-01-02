// Package command is what the panel does when its word is typed.
package command

import (
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Input is everything the entry read from the outside world.
type Input struct {
	spacecontract.Context
	Base basedir.Env
	Args []string
}

// Run carries out one call of the panel and returns its exit code.
func Run(o cli.Output, in Input) int {
	return 0
}
