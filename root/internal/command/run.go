package command

import (
	"errors"
	"strconv"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Input is everything the entry read from the outside world.
type Input struct {
	Args []string    // the arguments after the program name
	Env  []string    // the root's whole environment, handed on to a component
	Base basedir.Env // the variables the components directory is built on
}

// Run carries out one call of the root and returns its exit code. A
// forwarded word does not come back on macOS and Linux: the root has
// become the component.
func Run(o cli.Output, in Input) int {
	line, err := cli.ReadOptions(in.Args, nil)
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
	env, err := componentEnv(in.Env)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeDispatchDepthExceeded.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "limit": depthLimit},
			"forwarding %q would be hop %d of at most %d: a component's program leads back to the root", word.Name, depthLimit, depthLimit-1))
	}
	code, err := start(word.Program, append([]string{word.Program, word.Name}, args...), env)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeComponentStartFailed.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "error": err.Error()},
			"component %s claims %q but its program cannot be started: %v", word.Component, word.Name, err))
	}
	return code
}

// depthLimit is the depth the root refuses to forward to.
const depthLimit = 8

// componentEnv is the environment a component is started with: env without
// any earlier copy of the root's two variables, plus both, the depth one
// higher than env carried (absent counts as 0). They are read the way a
// component reads them (contract.Take), so both sides agree on what a stale
// or doubled value means.
func componentEnv(env []string) ([]string, error) {
	depth, rest := contract.Take(env)
	if depth+1 >= depthLimit {
		return nil, errors.New("the depth limit is reached")
	}
	return append(rest, contract.EnvVersion+"="+contract.Version, contract.EnvDepth+"="+strconv.Itoa(depth+1)), nil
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
// claim it, or none. With every manifest read, no claimant is a usage
// error (the words of the installed components are the command's
// definition); with a manifest set aside, the word may well be that one's.
func notClaimed(o cli.Output, reg *registry.Registry, dir, word string) int {
	for _, c := range reg.Conflicts {
		if c.Word == word {
			return o.Fail(cli.ExitFailed, CodeWordConflict.Fail(map[string]any{"word": word, "components": c.Components},
				"%q is claimed by the components %q; it is not forwarded until one does", word, c.Components))
		}
	}
	details := map[string]any{"word": word, "components_dir": dirOut(dir, nil), "broken": reg.Broken}
	if len(reg.Broken) == 0 {
		return o.Fail(cli.ExitUsage, CodeWordNotFound.Fail(details, "no installed component claims %q", word))
	}
	return o.Fail(cli.ExitFailed, CodeWordNotFound.Fail(details,
		"no usable manifest claims %q; %d manifest(s) set aside may be the one", word, len(reg.Broken)))
}
