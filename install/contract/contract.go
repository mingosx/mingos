// Package contract is what the install component is known by outside itself:
// its program's name and its words.
//
// Beside the root's contract package it is imported as installcontract.
package contract

import "github.com/mingosx/mingos/root/contract"

// Name is the installer's program name: the "program" of every output and
// the start of its file name in a release directory.
const Name = "mingos-install"

// The installer's words, as its manifest claims them and its command
// describes them.
var (
	Install = contract.Word{Name: "install",
		Description: "install mingos from a release directory, or update it to that release"}
	Uninstall = contract.Word{Name: "uninstall",
		Description: "remove mingos, and nothing else"}
)
