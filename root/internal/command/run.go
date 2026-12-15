package command

import (
	"errors"
	"fmt"
	"io"
	"runtime/debug"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/dispatch"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Identity is what every output of the root says about the root itself.
type Identity struct {
	Program  string `json:"program"` // always Name
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit the root was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; null when the build recorded nothing about it
}

// FieldDoc describes one field of the root's outputs.
type FieldDoc struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

// IdentityFields describes the fields of Identity, which --version prints
// alone and --help and every error object carry.
var IdentityFields = []FieldDoc{
	{"program", "string", "always " + Name + ": the output is the root's, not a forwarded component's"},
	{"version", "string", "the root's program version"},
	{"commit", "string", "the commit the root was built from; empty when the build recorded none (built with -buildvcs=false, or by default outside a git checkout)"},
	{"modified", "boolean or null", "true: that tree had uncommitted changes; false: it had none; null: the build recorded nothing about it, so whether the tree was clean is not known"},
}

// NewIdentity is the root's identity: its version constant and what the
// build recorded about its source (go build -buildvcs=true records the
// commit and whether the tree was modified; a build without it records
// neither, and the identity then says it does not know, not that the tree
// was clean).
func NewIdentity(version string, info *debug.BuildInfo) Identity {
	id := Identity{Program: Name, Version: version}
	if info == nil {
		return id
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			id.Commit = s.Value
		case "vcs.modified":
			modified := s.Value == "true"
			id.Modified = &modified
		}
	}
	return id
}

// Input is everything the entry read from the outside world.
type Input struct {
	Args     []string    // the arguments after the program name
	Env      []string    // the root's whole environment, handed on to a component
	Base     basedir.Env // the variables the components directory is built on
	Identity Identity
	Stdout   io.Writer
	Stderr   io.Writer
}

// Run carries out one call of the root and returns its exit code. A
// forwarded word does not come back on macOS and Linux: the root has
// become the component.
func Run(in Input) int {
	o := output{id: in.Identity, w: in.Stdout, errw: in.Stderr}
	req, err := Parse(in.Args)
	var usage *UsageError
	switch {
	case errors.As(err, &usage):
		return o.fail(cli.ExitUsage, CodeUsage, usage.Message, map[string]any{"options": optionNames()})
	case req.Help:
		return o.read(help(in))
	case req.Version:
		return o.read(in.Identity)
	}
	return forward(o, in, req)
}

// forward finds the component that claims the word and starts it.
func forward(o output, in Input, req Request) int {
	dir, err := contract.ComponentsDir(in.Base)
	if err != nil {
		return o.fail(ExitFailed, CodeComponentsDirUnreadable, "no components directory: "+err.Error(),
			map[string]any{"components_dir": dirOut(dir, err)})
	}
	reg, err := registry.Load(dir.Path)
	if err != nil {
		return o.fail(ExitFailed, CodeComponentsDirUnreadable, "the components directory cannot be read: "+err.Error(),
			map[string]any{"components_dir": dirOut(dir, err)})
	}
	word, found := lookupWord(reg, req.Word)
	if !found {
		return notClaimed(o, reg, dir, req.Word)
	}
	env, err := dispatch.Env(in.Env)
	if err != nil {
		return o.fail(ExitFailed, CodeDispatchDepthExceeded,
			fmt.Sprintf("forwarding %q would be hop %d of at most %d: a component's program leads back to the root", req.Word, dispatch.Limit, dispatch.Limit-1),
			map[string]any{"word": req.Word, "component": word.Component, "program": word.Program, "limit": dispatch.Limit})
	}
	code, err := start(word.Program, append([]string{word.Program, word.Name}, req.Args...), env)
	if err != nil {
		return o.fail(ExitFailed, CodeComponentStartFailed,
			fmt.Sprintf("component %s claims %q but its program cannot be started: %v", word.Component, word.Name, err),
			map[string]any{"word": word.Name, "component": word.Component, "program": word.Program, "error": err.Error()})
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
// claim it, or none. With every manifest read, no claimant is a usage
// error (the words of the installed components are the command's
// definition); with a manifest set aside, the word may well be that one's.
func notClaimed(o output, reg *registry.Registry, dir basedir.Dir, word string) int {
	for _, c := range reg.Conflicts {
		if c.Word == word {
			return o.fail(ExitFailed, CodeWordConflict,
				fmt.Sprintf("%q is claimed by %d components; it is not forwarded until one does", word, len(c.Components)),
				map[string]any{"word": word, "components": c.Components})
		}
	}
	details := map[string]any{"word": word, "components_dir": dirOut(dir, nil), "broken": brokenOut(reg.Broken)}
	if len(reg.Broken) == 0 {
		return o.fail(cli.ExitUsage, CodeWordNotFound, fmt.Sprintf("no installed component claims %q", word), details)
	}
	return o.fail(ExitFailed, CodeWordNotFound,
		fmt.Sprintf("no usable manifest claims %q; %d manifest(s) set aside may be the one", word, len(reg.Broken)), details)
}

// output writes the root's one JSON object.
type output struct {
	id   Identity
	w    io.Writer // stdout
	errw io.Writer // stderr, only for a result that could not be written
}

// read writes the result of a read-only call and returns the exit code: a
// reader gone away ends the root at once with 0; any other failed write is
// a failure — the result never reached the caller — told on stderr, the one
// channel left.
func (o output) read(v any) int {
	if err := cli.NewLines(o.w, true).Emit(v); err != nil {
		fmt.Fprintf(o.errw, "%s: writing the result to stdout failed: %v\n", Name, err)
		return ExitFailed
	}
	return cli.ExitOK
}

// errorOut is an error object carrying the root's identity.
type errorOut struct {
	*cli.Error
	Identity
}

// fail writes the error object and returns exit. A reader gone away does
// not turn a failure into a success: the code stands.
func (o output) fail(exit int, code Code, message string, details any) int {
	return o.write(exit, cli.NewError(string(code), message, code.hint(), details))
}

func (o output) write(exit int, e *cli.Error) int {
	_ = cli.NewLines(o.w, false).Emit(errorOut{e, o.id})
	return exit
}

// Crash is the error object for a bug, written by the entry's crash
// handler; it returns the code to exit with. It looks nothing up in
// CodeTable: the bug may be a row missing there, and the crash exit must
// not crash again.
func Crash(id Identity, w io.Writer, v any) int {
	return output{id: id, w: w}.write(ExitInternal, cli.NewError(string(CodeInternal), fmt.Sprintf("the root crashed: %v", v), crashHint, nil))
}
