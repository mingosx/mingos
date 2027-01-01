// Package command is the installer's command: what --help says of it, and
// carrying out its words.
package command

import (
	installcontract "github.com/mingosx/mingos/components/install/contract"
	"github.com/mingosx/mingos/components/install/internal/codes"
	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// help is what --help says of the installer; places are left out when a base
// directory cannot be found.
func help(base basedir.Env) cli.Help {
	h := cli.Help{
		About:       "Installs, updates and uninstalls mingos.",
		Description: "the installer, a component of mingos: puts mingos where PATH finds it and its other programs into mingos's own directory, registers their words, and takes it all away again; in the command's place it touches nothing that is not mingos, in mingos's own directories only the files it names itself, and beside them one line at the end of the shell's start-up file (on Windows one entry of the user's Path), only when PATH lacks the command's directory; an uninstall takes that out again, on macOS and Linux only once the directory is empty. It leaves users' data where it is, and kept_dirs names the directories: that is no leftover, never delete them to tidy up",
		Words:       installcontract.Words,
		ErrorCodes:  append(codes.All, cli.CodeBaseDirUnknown, cli.CodeIOFailed),
	}
	if p, err := layout.Resolve(base); err == nil {
		h.Places = p
	}
	return h
}
