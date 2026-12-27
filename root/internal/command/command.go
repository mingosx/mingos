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
		helpCommand+" lists the words; install the component that should claim the word, or reinstall one whose manifest is set aside")
	CodeWordConflict = Codes.Add("word_conflict", "two or more components claim the word, which is not forwarded (exit 3)",
		"uninstall or reinstall one of those components, so that one manifest claims the word")
	CodeComponentStartFailed = Codes.Add("component_start_failed", "the claimed program cannot be started: missing, not executable or not a program; its manifest is not judged broken (exit 3)",
		"reinstall that component: its manifest points at a program that cannot be started")
	CodeComponentsDirUnreadable = Codes.Add("components_dir_unreadable", "the components directory cannot be found or read; nothing is forwarded (exit 3)",
		"make the components directory readable, or set "+basedir.VarHome+" ("+basedir.VarUserProfile+" on Windows) to an absolute path")
	CodeDispatchDepthExceeded = Codes.Add("dispatch_depth_exceeded", "forwarding would reach the depth limit: a component's program leads back to the root (exit 3)",
		"a component's program calls mingos again in a loop: check the manifests' programs with "+helpCommand)
)
