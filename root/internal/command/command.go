// Package command is the root's command: its error codes, what --help says, and
// forwarding a word to the component that claims it.
//
// The root only forwards and describes itself: it keeps no state, starts
// nothing but the claimed program and never reaches the network.
package command

import (
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// helpCommand shows the whole self-description.
const helpCommand = contract.Name + " --help"

// Codes are the root's own error codes, beside those package cli has for every
// program.
var Codes cli.Codes

var (
	CodeWordNotFound = Codes.Add("word_not_found", "no manifest claims the word (exit 2)",
		helpCommand+" lists the words there are; if this one should be among them, run "+cli.InstallLine)
	CodeComponentStartFailed = Codes.Add("component_start_failed", "the claimed program cannot be started: missing, not executable or not a program; its manifest is not judged broken (exit 3)",
		"run "+cli.InstallLine)
	CodeComponentsDirUnreadable = Codes.Add("components_dir_unreadable", "the components directory cannot be found or read; nothing is forwarded (exit 3)",
		"make the components directory readable, or set "+basedir.VarHome+" ("+basedir.VarUserProfile+" on Windows) to an absolute path")
)
