package command

import (
	"errors"
	"io"
	"runtime/debug"
	"strconv"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// FieldDoc describes one field of the root's outputs.
type FieldDoc struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

// IdentityFields describes the fields of cli.Identity, which
// --version prints alone and --help and every error object carry.
var IdentityFields = []FieldDoc{
	{"program", "string", "always " + Name + ": the output is the root's, not a forwarded component's"},
	{"version", "string", "the root's program version"},
	{"commit", "string", "the commit the root was built from; empty when the build recorded none (built with -buildvcs=false, or by default outside a git checkout)"},
	{"modified", "boolean or null", "true: that tree had uncommitted changes; false: it had none; null: the build recorded nothing about it, so whether the tree was clean is not known"},
}

// Input is everything the entry read from the outside world.
type Input struct {
	Args   []string         // the arguments after the program name
	Env    []string         // the root's whole environment, handed on to a component
	Base   basedir.Env      // the variables the components directory is built on
	Build  *debug.BuildInfo // what go build recorded about the root; nil when nothing
	Stdout io.Writer
	Stderr io.Writer
}

// Run carries out one call of the root and returns its exit code. A
// forwarded word does not come back on macOS and Linux: the root has
// become the component.
func Run(in Input) int {
	o := cli.Output{Identity: cli.NewIdentity(Name, in.Build), Stdout: in.Stdout, Stderr: in.Stderr}
	req, err := Parse(in.Args)
	switch {
	case err != nil:
		return o.Fail(cli.ExitUsage, err)
	case req.Help:
		return o.Done(help(o.Identity, in.Base))
	case req.Version:
		return o.Done(o.Identity)
	}
	return forward(o, in, req)
}

// forward finds the component that claims the word and starts it.
func forward(o cli.Output, in Input, req Request) int {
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
	word, found := lookupWord(reg, req.Word)
	if !found {
		return notClaimed(o, reg, dir, req.Word)
	}
	env, err := componentEnv(in.Env)
	if err != nil {
		return o.Fail(cli.ExitFailed, CodeDispatchDepthExceeded.Fail(
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "limit": depthLimit},
			"forwarding %q would be hop %d of at most %d: a component's program leads back to the root", word.Name, depthLimit, depthLimit-1))
	}
	code, err := start(word.Program, append([]string{word.Program, word.Name}, req.Args...), env)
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
	d, rest := contract.Take(env)
	if d.Depth+1 >= depthLimit {
		return nil, errors.New("the depth limit is reached")
	}
	return append(rest, contract.EnvVersion+"="+contract.Version, contract.EnvDepth+"="+strconv.Itoa(d.Depth+1)), nil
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
				"%q is claimed by %d components; it is not forwarded until one does", word, len(c.Components)))
		}
	}
	details := map[string]any{"word": word, "components_dir": dirOut(dir, nil), "broken": brokenOut(reg.Broken)}
	if len(reg.Broken) == 0 {
		return o.Fail(cli.ExitUsage, CodeWordNotFound.Fail(details, "no installed component claims %q", word))
	}
	return o.Fail(cli.ExitFailed, CodeWordNotFound.Fail(details,
		"no usable manifest claims %q; %d manifest(s) set aside may be the one", word, len(reg.Broken)))
}
