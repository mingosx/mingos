// Package command is the installer's command: what --help says of it, and
// carrying out its words.
package command

import (
	"runtime"
	"strings"

	installcontract "github.com/mingosx/mingos/components/install/contract"
	"github.com/mingosx/mingos/components/install/internal/codes"
	"github.com/mingosx/mingos/components/install/internal/layout"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
)

// help is what --help says of the installer; places are left out when a base
// directory cannot be found.
func help(base basedir.Env) cli.Help {
	example := cli.InstallLine + " -s -- install " + spacecontract.Name
	if runtime.GOOS == "windows" {
		example = `$text = ` + strings.TrimSuffix(cli.InstallLine, " | iex") + ` -ErrorAction Stop; iex "& { $text } install ` + spacecontract.Name + `"`
	}
	options := "Optional components: " + strings.Join(layout.Options(), ", ") +
		". Use comma-separated names or all by itself.\nThe usual line installs the core and updates registered components.\nTo add " + spacecontract.Name + " (requires Git), run\n" + example +
		"\nTo remove " + spacecontract.Name + " alone, leaving its data, run\nmingos uninstall --components " + spacecontract.Name
	h := cli.Help{
		About:       "Installs, updates and uninstalls mingos.\n" + options,
		Description: options + "\nThe installer puts mingos where PATH finds it and its other programs into mingos's own directory, registers their words, and takes them away again, all of mingos or only components; in the command's place it touches nothing that is not mingos, in mingos's own directories only the files it names itself, and beside them one line at the end of the shell's start-up file (on Windows one entry of the user's Path), only when PATH lacks the command's directory; an uninstall of all of mingos takes that out again, on macOS and Linux only once the directory is empty. It leaves users' data where it is, and kept_dirs names the directories: that is no leftover, never delete them to tidy up",
		Words:       installcontract.Words,
		ErrorCodes:  append(codes.All, cli.CodeBaseDirUnknown, cli.CodeIOFailed, gittool.Unavailable),
	}
	if p, err := layout.Resolve(base); err == nil {
		h.Places = p
	}
	return h
}
