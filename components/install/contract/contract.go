// Package contract is what the install component is known by outside itself: its
// name and its words, from which package layout makes its entry in the table of
// the programs. Every component has these two here.
//
// It is imported as installcontract, the root's as contract.
package contract

import "github.com/mingosx/mingos/shared/cli"

// Name is the component's name.
const Name = "install"

// From is the option of install that names the release directory.
const From = "--from"

// Words are the component's words, each described here alone; what it does is in
// package command, by its name.
var Words = []cli.Word{
	{Name: "install", Description: "install mingos from a release directory, or update it to that release", Options: []cli.Option{
		{Name: From, Value: "DIR", Description: "the release directory to install from, needed; relative to the working directory"},
	}},
	{Name: "uninstall", Description: "remove mingos; the data its components keep for you stays"},
}
