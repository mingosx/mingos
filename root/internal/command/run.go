package command

import (
	"slices"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/handover"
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
	line, err := cli.ReadOptions(in.Args)
	switch {
	case len(in.Args) == 0 && o.Terminal: // a person who typed the name alone
		if word := defaultWord(in.Base); word != "" {
			in.Args = []string{word}
			return forward(o, in, cli.Line{Rest: in.Args})
		}
		// one who does not know the words yet; still no word was given
		_ = o.Done(help(o, in.Base))
		return cli.ExitUsage
	case err != nil:
		return o.Fail(cli.ExitUsage, cli.WrongLine(contract.Name, "%v", err))
	case len(line.Rest) > 0:
		return forward(o, in, line)
	case line.Help:
		return o.Done(help(o, in.Base))
	case line.Version:
		return o.Version()
	}
	return o.Fail(cli.ExitUsage, cli.WrongLine(contract.Name, "no word given: %s <word> [arguments...]", contract.Name))
}

// defaultWord is the word a bare call stands for, "" when no component claims
// one. A directory that cannot be read has none: the help then says why.
func defaultWord(base basedir.Env) string {
	dir, err := contract.ComponentsDir(base)
	if err != nil {
		return ""
	}
	reg, _ := registry.Load(dir)
	for _, w := range reg.Words {
		if w.Default {
			return w.Name
		}
	}
	return ""
}

// forward finds the component that claims the word and starts it. --help and
// --version before the word are the word's.
func forward(o cli.Output, in Input, line cli.Line) int {
	name := line.Rest[0]
	before := in.Args[:len(in.Args)-len(line.Rest)]
	if len(before) > 0 && before[len(before)-1] == "--" {
		before = before[:len(before)-1]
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
	i := slices.IndexFunc(reg.Words, func(w registry.Word) bool { return w.Name == name })
	if i < 0 {
		return o.Fail(cli.ExitUsage, CodeWordNotFound.Fail(
			map[string]any{"word": name, "components_dir": dirOut(dir, nil), "broken": reg.Broken}, "no installed component claims %q", name))
	}
	word := reg.Words[i]
	args := slices.Concat([]string{word.Program, word.Name}, before, line.Rest[1:])
	code, err := handover.To(word.Program, args, in.Env)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeComponentStartFailed.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "error": err.Error()},
			"component %s claims %q but its program cannot be started: %v", word.Component, word.Name, err))
	}
	return code
}
