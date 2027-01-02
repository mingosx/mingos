// Package contract is what the panel component is known by outside itself: its
// name and its words, from which package layout makes its entry in the table of
// the programs.
//
// It is imported as panelcontract.
package contract

import "github.com/mingosx/mingos/shared/cli"

// Name is the component's name.
const Name = "panel"

// Words are the component's words.
var Words = []cli.Word{{Name: Name, Description: "see your spaces and start an AI tool in one", Default: true}}
