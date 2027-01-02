package command

import (
	"path/filepath"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// helpOut is the root's self-description, what the components directory holds
// right now included. It reads the manifests through the same registry
// forwarding uses and starts no component.
type helpOut struct {
	cli.Help
	Words         []registry.Word   `json:"words"` // Help's, each with the component that claims it
	Broken        []registry.Broken `json:"broken"`
	ComponentsDir dirDoc            `json:"components_dir"`
}

// Human is the help at a terminal, and after it why words are missing there.
func (h helpOut) Human() string {
	s := h.Help.Human()
	if h.ComponentsDir.Error != "" {
		s += "\n\nthe words cannot be listed: " + h.ComponentsDir.Error + "\nhint: " + CodeComponentsDirUnreadable.Hint
	}
	for _, b := range h.Broken {
		s += "\n\nthe words of " + filepath.Join(h.ComponentsDir.Path, b.File) + " are missing here: " + b.Detail +
			"\nhint: run the install line above; if this is still said then, remove that file"
	}
	return s
}

// dirDoc is the components directory; Error is set when it could not be
// found or read.
type dirDoc struct {
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

func dirOut(path string, err error) dirDoc {
	doc := dirDoc{Path: path}
	if err != nil {
		doc.Error = err.Error()
	}
	return doc
}

func help(o cli.Output, base basedir.Env) helpOut {
	reg := registry.Empty()
	dir, err := contract.ComponentsDir(base)
	if err == nil {
		reg, err = registry.Load(dir)
	}
	var words []cli.Word
	for _, w := range reg.Words {
		words = append(words, cli.Word{Name: w.Name, Description: w.Description})
	}
	return helpOut{
		Help: o.Help(cli.Help{
			About:       "mingos is a working environment for AI coding tools.",
			Usage:       "mingos [--help | --version] | mingos <word> [arguments...]",
			Description: "the root: forwards <word> and its arguments, unchanged, to the component whose manifest in the components directory claims it, and exits with the component's code; --help and --version before a word are the word's; no word at all, at a terminal, is the word a manifest marks default; it keeps no state and reaches no network",
			Words:       words,
			ErrorCodes:  Codes,
		}),
		Words: reg.Words, Broken: reg.Broken, ComponentsDir: dirOut(dir, err),
	}
}
