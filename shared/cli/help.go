package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Help is what every program's --help says, after any word of it too. A
// program with more to say embeds it. It says mingos <word>, never the
// program's own name: a component is not on PATH.
type Help struct {
	Identity
	About       string   `json:"-"`     // what it is in one line, for a person
	Usage       string   `json:"usage"` // made of the words; the root, which has none of its own, gives one
	Description string   `json:"description"`
	Words       []Word   `json:"words"`
	Places      any      `json:"places,omitempty"` // where the program keeps files, in a shape of its own; nil when it tells of none
	Options     []Option `json:"options"`
	ExitCodes   []Exit   `json:"exit_codes"`
	ErrorCodes  []Code   `json:"error_codes"`
	InstallLine string   `json:"install_or_update"`
}

// Help is h with what is the same for every program.
func (o Output) Help(h Help) Help {
	h.Identity, h.Options, h.ExitCodes, h.InstallLine = o.Identity, options, exits, InstallLine
	usage := ""
	for _, w := range h.commands() {
		usage += strings.TrimRight(" | mingos "+w.Name+" "+w.Argument, " ")
		for _, o := range w.Options {
			option := o.Name + " " + o.Value
			if o.Optional {
				option = "[" + option + "]"
			}
			usage += " " + option
		}
	}
	h.Usage = cmp.Or(h.Usage, strings.TrimPrefix(usage, " | "))
	h.Description += ". People run it by hand too: when stdout is a terminal, the same result is words, how it ended last, and an error is on stderr. Anywhere else, one JSON object on stdout, stderr silent"
	h.ErrorCodes = slices.Concat(h.ErrorCodes, []Code{codeUsage, codeInternal})
	return h
}

func (h Help) commands() []Word {
	var commands []Word
	for _, w := range h.Words {
		if len(w.Actions) == 0 {
			commands = append(commands, w)
		}
		for _, action := range w.Actions {
			action.Name = w.Name + " " + action.Name
			commands = append(commands, action)
		}
	}
	return commands
}

// Human is the help at a terminal.
func (h Help) Human() string {
	s := h.About + "\n\nusage: " + h.Usage + "\n\n"
	commands := h.commands()
	width := 10
	for _, w := range commands {
		width = max(width, len(w.Name))
	}
	for _, w := range commands {
		s += fmt.Sprintf("  %-*s %s\n", width, w.Name, w.Description)
	}
	return s + "\ninstall or update: " + h.InstallLine
}
