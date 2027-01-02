// Package contract is what the install component is known by outside itself: its
// name and its words, from which package layout makes its entry in the table of
// the programs. Every component has these two here.
//
// It is imported as installcontract, the root's as contract.
package contract

import (
	"runtime"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
)

// Name is the component's name.
const Name = "install"

const (
	From       = "--from"
	Components = "--components"
)

// Words are the component's words, each described here alone; what it does is in
// package command, by its name.
var Words = []cli.Word{
	{Name: "install", Description: "install mingos from a release directory, or update it to that release", Options: []cli.Option{
		{Name: From, Value: "DIR", Missing: missingFrom, Description: "the release directory to install from, needed; relative to the working directory"},
		{Name: Components, Value: "NAMES", Optional: true, Description: "give comma-separated component names or all by itself. By default install just the core and update registered components"},
	}},
	{Name: "uninstall", Description: "remove mingos, or only the components you name; the data components keep for you stays", Options: []cli.Option{
		{Name: Components, Value: "NAMES", Optional: true, Description: "remove only these optional components: comma-separated names, or all by itself for every optional one. By default all of mingos goes"},
	}},
}

// InstallLineWith is the install line that adds the optional component name, as
// a person types it into sh, on Windows into PowerShell.
func InstallLineWith(name string) string {
	if runtime.GOOS == "windows" {
		return `$text = ` + strings.TrimSuffix(cli.InstallLine, " | iex") + ` -ErrorAction Stop; iex "& { $text } install ` + name + `"`
	}
	return cli.InstallLine + " -s -- install " + name
}

func missingFrom(line cli.Line) *cli.Error {
	e := cli.WrongLine("mingos install", "install needs a release directory: %s DIR", From)
	if line.Values[Components] == "" {
		e.Hint = "run " + cli.InstallLine // it downloads a release and names it
	}
	return e
}
