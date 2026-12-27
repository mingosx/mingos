// Package contract is what the install component is known by outside itself:
// its program's name and its words. Every component has its words here, where
// package layout takes them from: the installer writes the manifest, no
// component its own.
//
// It is imported as installcontract, the root's as contract.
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
		Description: "remove mingos; the data its components keep for you stays"}
)
