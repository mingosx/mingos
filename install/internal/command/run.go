package command

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	format "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// versionLimit bounds the trial run of a release's root.
const versionLimit = 15 * time.Second

// Input is everything the entry read from the outside world.
type Input struct {
	Args      []string    // the arguments after the program name
	Base      basedir.Env // the variables the base directories are built on
	Cwd       string      // the working directory; "" when it could not be read
	PathList  string      // PATH
	Child     []string    // the environment, the root's two variables taken out, for the trial run of a release's root
	Forwarded bool        // the root started this process
	Self      string      // this program's absolute path; "" when it could not be read
	Identity  program.Identity
	Module    string // the module this program was built from
	GOOS      string
	GOARCH    string
	Clock     install.Clock
	Stdout    io.Writer
	Stderr    io.Writer
}

// Run carries out one call and returns its exit code.
func Run(in Input) int {
	o := output{id: in.Identity, w: in.Stdout, errw: in.Stderr}
	req, err := Parse(in.Args)
	var usage *UsageError
	switch {
	case errors.As(err, &usage):
		e := program.Fail(program.CodeUsage, map[string]any{"words": wordNames(), "options": optionNames()}, "%s", usage.Message)
		if help := helpCommand(in, req.Word); help != "" {
			e.Hint = help + " lists the words and their options"
		}
		return o.fail(e)
	case req.Help:
		return o.read(help(in))
	case req.Version:
		return o.read(in.Identity)
	}
	if req.Word == WordUninstall {
		// An uninstall that failed half way has taken its word off the root
		// already: what the caller typed may no longer be there to run.
		o.instead = program.UninstallLine
	}
	places, err := layout.Resolve(in.Base)
	if err != nil {
		return o.fail(program.Fail(program.CodeBaseDirUnknown, map[string]string{"error": err.Error()}, "no base directory: %v", err))
	}
	c := install.Config{
		Places: places, Self: in.Identity,
		Words: ManifestWords(), PathList: in.PathList, Forwarded: in.Forwarded, Program: in.Self, Clock: in.Clock,
	}
	if req.Word == WordUninstall {
		r, err := install.Uninstall(c)
		return o.done(err, uninstallOut{in.Identity, r})
	}
	from, err := sourceDir(req.From, in.Cwd)
	if err != nil {
		return o.fail(err)
	}
	rel, err := release.Take(from, wanted(in))
	if err != nil {
		return o.fail(err)
	}
	if err := rel.Starts(in.Child, versionLimit); err != nil {
		return o.fail(err)
	}
	r, err := install.Install(c, rel, req.DryRun)
	return o.done(err, installOut{in.Identity, r})
}

// wanted is what a release must hold for this process: both programs built
// from its module for its platform.
func wanted(in Input) release.Want {
	return release.Want{
		GOOS: in.GOOS, GOARCH: in.GOARCH,
		Root:      release.Program{Name: format.Root.Name, Package: in.Module + "/" + format.Root.Package},
		Installer: release.Program{Name: format.Installer.Name, Package: in.Module + "/" + format.Installer.Package},
	}
}

type installOut struct {
	program.Identity
	install.Result
}

type uninstallOut struct {
	program.Identity
	install.UninstallResult
}

// helpCommand is the help command that runs where the caller typed this
// one: through the root when the root forwarded it — the installer is not
// on PATH — else this program by its own path; "" when neither is known.
func helpCommand(in Input, word string) string {
	switch {
	case !slices.Contains(wordNames(), word):
		word = "" // no word, or one this program does not have: its whole help
	default:
		word = " " + word
	}
	switch {
	case in.Forwarded && word != "":
		return install.RootName + word + " --help"
	case in.Self != "":
		return install.Quote(in.Self) + word + " --help"
	}
	return ""
}

// sourceDir is --from as an absolute path.
func sourceDir(from, cwd string) (string, error) {
	switch {
	case from == "":
		return "", program.Fail(program.CodeNoSource, nil, "no release directory: --from was not given")
	case filepath.IsAbs(from):
		return filepath.Clean(from), nil
	case cwd == "":
		e := program.Fail(program.CodeNoSource, map[string]string{"source": from},
			"--from %s is relative and the working directory cannot be read", from)
		e.Hint = "give --from as an absolute path"
		return "", e
	}
	return filepath.Join(cwd, from), nil
}

// output writes the installer's one JSON object.
type output struct {
	id      program.Identity
	w       io.Writer // stdout
	errw    io.Writer // stderr, only for a result that could not be written
	instead string    // the command a hint ends in, for a word that has one of its own; "" for the code's
}

// read writes the result of a read-only call: a reader gone away ends the
// process at once with 0; any other failed write is told on stderr.
func (o output) read(v any) int { return o.emit(true, cli.ExitOK, v) }

// done writes the result of a word that writes, or its error. A reader
// gone away changes nothing: the exit code is the result's.
func (o output) done(err error, result any) int {
	if err != nil {
		return o.fail(err)
	}
	return o.emit(false, cli.ExitOK, result)
}

// errorOut is an error object carrying the installer's identity.
type errorOut struct {
	*cli.Error
	program.Identity
}

func (o output) fail(err error) int {
	var e *program.Error
	if !errors.As(err, &e) {
		panic(fmt.Sprintf("command: an error without a code: %v", err)) // every failure is built with one
	}
	exit := ExitFailed
	if e.Code == program.CodeUsage {
		exit = cli.ExitUsage
	}
	return o.emit(false, exit, errorOut{cli.NewError(string(e.Code), e.Message, program.HintFor(e, o.instead), e.Details), o.id})
}

func (o output) emit(readOnly bool, exit int, v any) int {
	err := cli.NewLines(o.w, readOnly).Emit(v)
	if err != nil && !errors.Is(err, cli.ErrBrokenPipe) {
		fmt.Fprintf(o.errw, "%s: writing the result to stdout failed: %v\n", program.Name, err)
		return ExitFailed
	}
	return exit
}

// Crash is the error object for a bug, written by the entry's crash
// handler; it returns the code to exit with. It looks nothing up in
// the code table: the bug may be a row missing there.
func Crash(id program.Identity, w io.Writer, v any) int {
	_ = cli.NewLines(w, false).Emit(errorOut{cli.NewError(string(program.CodeInternal), fmt.Sprintf("the installer crashed: %v", v), program.CrashHint, nil), id})
	return ExitInternal
}
