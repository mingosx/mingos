// Package command is the installer's command: its words with their options, what
// --help says of them, and carrying out a word.
package command

import (
	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/codes"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

const optFrom = "--from"

var words = []cli.Word{
	{Name: installcontract.Install.Name, Description: installcontract.Install.Description, Options: []cli.Option{
		{Name: optFrom, Value: "DIR", Description: "the release directory to install from, needed; relative to the working directory"},
	}},
	{Name: installcontract.Uninstall.Name, Description: installcontract.Uninstall.Description},
}

type helpOut struct {
	cli.Help
	Places *layout.Places `json:"places"` // null when a base directory cannot be found
}

func help(o cli.Output, base basedir.Env) helpOut {
	h := helpOut{Help: o.Help(cli.Help{
		About:       "Installs, updates and uninstalls mingos.",
		Description: "the installer, a component of mingos: puts mingos where PATH finds it and its other programs into mingos's own directory, registers their words, and takes it all away again; in the command's place it touches nothing that is not mingos, in mingos's own directories only the files it names itself, and beside them one line at the end of the shell's start-up file (on Windows one entry of the user's Path), only when PATH lacks the command's directory; an uninstall takes that out again, on macOS and Linux only once the directory is empty. It leaves users' data where it is, and kept_dirs names the directories: that is no leftover, never delete them to tidy up",
		Words:       words,
		ErrorCodes:  append(codes.All, cli.CodeBaseDirUnknown, cli.CodeIOFailed),
	})}
	if p, err := layout.Resolve(base); err == nil {
		h.Places = &p
	}
	return h
}
