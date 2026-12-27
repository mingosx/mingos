package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// EnvHops is the variable that counts how many words the root has forwarded on
// the way to a component, this one included. The root alone looks at it, and
// nobody sets it back: what a component starts goes on counting.
const EnvHops = "MINGOS_DISPATCH_DEPTH"

// hopLimit is the forward the root refuses, so that a component whose program
// leads back to the root ends.
const hopLimit = 20

// Input is everything the entry read from the outside world.
type Input struct {
	Args []string    // the arguments after the program name
	Env  []string    // the root's whole environment, handed on to a component
	Hops string      // EnvHops
	Base basedir.Env // the variables the components directory is built on
}

// Run carries out one call of the root and returns its exit code. A
// forwarded word does not come back on macOS and Linux: the root has
// become the component.
func Run(o cli.Output, in Input) int {
	line, err := cli.ReadOptions(in.Args, cli.Word{})
	switch {
	case len(in.Args) == 0 && o.Terminal: // a person who does not know the words yet; still no word was given
		_ = o.Done(help(o, in.Base))
		return cli.ExitUsage
	case err != nil:
		return o.Fail(cli.ExitUsage, cli.WrongLine(contract.Name, "%v", err))
	case len(line.Rest) > 0:
		return forward(o, in, line)
	case line.Help:
		return o.Done(help(o, in.Base))
	case line.Version:
		return o.Done(o.Identity)
	}
	return o.Fail(cli.ExitUsage, cli.WrongLine(contract.Name, "no word given: %s <word> [arguments...]", contract.Name))
}

// forward finds the component that claims the word and starts it. --help and
// --version before the word are the word's.
func forward(o cli.Output, in Input, line cli.Line) int {
	name, args := line.Rest[0], line.Rest[1:]
	if line.Version {
		args = append([]string{"--version"}, args...)
	}
	if line.Help {
		args = append([]string{"--help"}, args...)
	}
	dir, err := contract.ComponentsDir(in.Base)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeComponentsDirUnreadable.Fail(map[string]any{"components_dir": dirOut(dir, err)},
			"no components directory: %v", err))
	}
	reg, err := registry.Load(dir)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeComponentsDirUnreadable.Fail(map[string]any{"components_dir": dirOut(dir, err)},
			"the components directory cannot be read: %v", err))
	}
	word, found := lookupWord(reg, name)
	if !found {
		return notClaimed(o, reg, dir, name)
	}
	hops, _ := strconv.Atoi(in.Hops) // none yet: 0
	if hops++; hops >= hopLimit {
		return o.Fail(cli.ExitFailed, CodeDispatchDepthExceeded.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "limit": hopLimit},
			"forwarding %q would be forward %d in a row: a component's program leads back to the root", word.Name, hops))
	}
	env := slices.DeleteFunc(in.Env, func(kv string) bool { return strings.HasPrefix(kv, EnvHops+"=") })
	env = append(env, EnvHops+"="+strconv.Itoa(hops))
	code, err := start(word.Program, append([]string{word.Program, word.Name}, args...), env)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeComponentStartFailed.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "error": err.Error()},
			"component %s claims %q but its program cannot be started: %v", word.Component, word.Name, err))
	}
	return code
}

func lookupWord(reg *registry.Registry, name string) (registry.Word, bool) {
	for _, w := range reg.Words {
		if w.Name == name {
			return w, true
		}
	}
	return registry.Word{}, false
}

// notClaimed reports a word no single manifest claims: two that both
// claim it, or none.
func notClaimed(o cli.Output, reg *registry.Registry, dir, word string) int {
	for _, c := range reg.Conflicts {
		if c.Word == word {
			return o.Fail(cli.ExitFailed, CodeWordConflict.Fail(map[string]any{"word": word, "components": c.Components},
				"%q is claimed by the components %q; it is not forwarded until one does", word, c.Components))
		}
	}
	return o.Fail(cli.ExitUsage, CodeWordNotFound.Fail(
		map[string]any{"word": word, "components_dir": dirOut(dir, nil), "broken": reg.Broken}, "no installed component claims %q", word))
}
