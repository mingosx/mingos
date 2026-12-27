package command

import (
	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// HelpDoc is the installer's only self-description, generated from the
// command definition; --help before or after a word prints this same
// document.
type HelpDoc struct {
	cli.Identity
	Usage       string          `json:"usage"`
	Description string          `json:"description"`
	Words       []contract.Word `json:"words"`
	Options     cli.Options     `json:"options"`
	ExitCodes   []cli.Exit      `json:"exit_codes"`
	ErrorCodes  []cli.Code      `json:"error_codes"`
	Places      *layout.Places  `json:"places"` // null when a base directory cannot be found
}

// Human is the help at a terminal.
func (h HelpDoc) Human() string {
	var words [][2]string
	for _, w := range h.Words {
		words = append(words, [2]string{w.Name, w.Description})
	}
	return cli.HumanHelp(installcontract.Name+" installs, updates and uninstalls mingos.", h.Usage, words)
}

func help(id cli.Identity, base basedir.Env) HelpDoc {
	h := HelpDoc{
		Identity:    id,
		Usage:       installcontract.Name + " [--help | --version] | " + installcontract.Name + " install --from DIR | " + installcontract.Name + " uninstall",
		Description: "the installer, a component of mingos: puts the root mingos where PATH finds it and itself beside it off PATH, registers install and uninstall with the root (mingos install, mingos uninstall), and takes them away again; in the root's place it touches nothing that is not mingos, in mingos's own directories only the files it names itself, and beside them one line at the end of the shell's start-up file (on Windows one entry of the user's Path), only when PATH lacks the root's directory; an uninstall takes that out again, on macOS and Linux only once the directory is empty. " + cli.ByHand,
		Words:       Words,
		Options:     Options,
		ExitCodes:   cli.Exits,
		ErrorCodes:  append(program.Codes, cli.Internal),
	}
	if p, err := layout.Resolve(base); err == nil {
		h.Places = &p
	}
	return h
}
