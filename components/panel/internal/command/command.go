// Package command is what the panel does when its word is typed: it shows the
// screen and, once that is gone, hands the terminal to the tool chosen there, or
// installs the component chosen there and opens the panel anew.
package command

import (
	panelcontract "github.com/mingosx/mingos/components/panel/contract"
	"github.com/mingosx/mingos/components/panel/internal/ui"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/settings"
)

var (
	codes       = cli.Codes{cli.CodeBaseDirUnknown, cli.CodeIOFailed}
	checkFailed = codes.Add("check_failed", "the command set to run before the tool did not succeed, or Ctrl-C was pressed while it ran; the tool was not started",
		"see what that command said above, then run mingos again")
	toolFailed = codes.Add("tool_start_failed", "the AI tool, or after an install the panel, cannot be started",
		"check that its program runs when typed by name, then run mingos again")
	installFailed = codes.Add("install_failed", "the component chosen in the panel was not installed: the install line did not succeed or left it unregistered, or Ctrl-C was pressed while it ran",
		"run the install line again")
)

func help(own string) cli.Help {
	h := cli.Help{Words: panelcontract.Words, About: "See your spaces and start an AI tool in one.", ErrorCodes: codes,
		Description: `A screen for a person at a terminal, with no result to read; it changes spaces only by running mingos-space. Its components page uninstalls a component by running mingos-install; to install one it runs the install line once the screen is gone, and opens the panel that line installed. In settings.json in mingos's own directory, "language" (zh or en) sets the language of the screen, whose settings page writes it, and "before_start" names what to run before a tool starts, by the tool's program name: {"before_start": {"claude": ["program", "argument"]}}. The tool starts only if that succeeds; no shell is involved, and relative paths are not run. An item or a tool's program name that mingos does not know keeps every tool from starting`}
	if own != "" {
		h.Places = map[string]string{"settings": settings.File(own), "tools": ui.ChoicesFile(own)}
	}
	return h
}
