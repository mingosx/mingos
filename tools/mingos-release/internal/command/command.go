// Package command is the release tool's command: its one definition
// (commands, options, exit codes), the parsing of a command line, the
// self-description --help prints, and the outputs.
//
// Every output is machine-readable — exactly one JSON object on stdout,
// nothing on stderr — and carries the tool's program and version.
package command

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-release/internal/publish"
)

// Name is the tool's program name, the "program" of every output.
const Name = "mingos-release"

// Exit codes beyond the shared 0, 1 and 2.
const (
	ExitFailed   = 3 // the command stopped before its end: the error object says why and, for publish, what the run wrote and read; stderr when stdout could not be written
	ExitInternal = 4 // a bug in the tool
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "built; published, or it already was (the outcome says which); a dry run listed what a run would write; help or version printed"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "never from this tool: a build and a publish are one unit each"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong"},
	{Code: ExitFailed, Name: "failed", Meaning: "the command stopped before its end: the error object's code says why; for publish its run lists every write call the run made on GitHub (empty when it wrote nothing there, as in a dry run; a dry run that can tell the run would fail says the same); or the result could not be written to stdout (stderr says why)"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in the tool"},
}

// The commands.
const (
	CmdBuild   = "build"
	CmdPublish = "publish"
)

// Command is one command of the tool.
type Command struct {
	Name        string   `json:"name"`
	Arguments   string   `json:"arguments"`
	Options     []string `json:"options"`
	Description string   `json:"description"`
	Output      string   `json:"output"`
}

// Commands are the tool's commands.
var Commands = []Command{
	{Name: CmdBuild, Arguments: "<commit>: a full or short id, a branch or a tag of the main checkout (the repository of the working directory)", Options: []string{},
		Description: "build the commit's release in a clean clone — the root and the installer for every system of the release, CGO_ENABLED=0 -trimpath -buildvcs=true, and SHA256SUMS — check each program's build information, scan each program for the private list's words, /Users/, /home/ and this machine's home (SHA256SUMS, holding only their names and fingerprints, is not scanned), start this machine's two programs for the release's version, and only then put the release in place of the fixed release directory, wholly; the main checkout is only read",
		Output:      "commit (full id), tag, dir (the fixed release directory), dir_base_from (the variable the cache base came from), files [{name, size, sha256}] — every file it wrote"},
	{Name: CmdPublish, Arguments: "<commit>: as for build; it must be main's head", Options: []string{optDryRun, optYes},
		Description: "publish the commit's release on GitHub as the machine account, given only in GH_TOKEN: local main must be the remote's main and the commit its head, the token the machine account's, the verdict (go tool mingos-test verdict in a clean clone) passed, the build clean; the tag v<version> (the version both programs carry) must be free or on the commit. A draft first — a draft an earlier run left is taken over, what it holds right kept — then the uploads, every asset read back and held to the build, and only then public and the latest; GitHub makes the tag on the commit then. Every update of the draft and the call that makes it public name the tag. The outcome of that call is taken from the release read back after it, not from its reply; once it is made nothing more is written. A release already public is never changed: the same build is already_published, another is refused. The title and notes are a fixed template of the tag, the commit id and constant text, not scanned; the main checkout is only read; below the cache base only the verdict writes, its pass record (mingos/test, written by go tool mingos-test)",
		Output:      "every error object of publish but a usage error carries run {wrote: [each write call the run made on GitHub, in order, as a sentence; one gh reported as failed ends in \"" + publish.FailedMark + "\" — it may still have taken effect]}, empty when it wrote nothing there; run never says where the release stands. Otherwise: dry_run, outcome (published | already_published; a dry run's is what the run would report), commit, tag, title, notes (in full), url, plan (a dry run's: draft {id, target} taken over or null, keep, delete, upload — asset names), files [{name, size, sha256}] — every file of the release"},
}

const (
	optHelp    = "--help"
	optVersion = "--version"
	optDryRun  = "--dry-run"
	optYes     = "--yes"
	optEnd     = "--"
)

// Option is one option.
type Option struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Commands    []string `json:"commands"` // the commands it follows; empty: anywhere before --
	Description string   `json:"description"`
}

// Options lists every option; all are switches, which take no value.
var Options = []Option{
	{Name: optHelp, Short: "-h", Commands: []string{},
		Description: "print this description and exit 0; before or after a command, never after --"},
	{Name: optVersion, Commands: []string{},
		Description: "print the tool's identity (program, version, commit, modified) and exit 0"},
	{Name: optDryRun, Commands: []string{CmdPublish},
		Description: "write nothing on GitHub, in the main checkout or in the fixed release directory: check everything a run checks (the verdict and the build included — the verdict may record a pass below the cache base, as go tool mingos-test verdict does) and list what it would upload and write — a snapshot of GitHub now; the run's own result counts. A refusal is the run's, with its exit code"},
	{Name: optYes, Commands: []string{CmdPublish},
		Description: "publish: the release becomes public, which cannot be taken back; without --dry-run or --yes publish is refused"},
	{Name: optEnd, Commands: []string{},
		Description: "end of the options: what follows is an argument even when it starts with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Command       string
	Commit        string
	DryRun, Yes   bool
}

// UsageError is a command line the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Parse reads the arguments after the program name. Options stand before
// or after the command and its commit, until --; --help anywhere there wins
// over everything else, then the first wrong thing, then --version.
func Parse(args []string) (Request, error) {
	p := parser{args: args, seen: map[string]bool{}}
	for p.i < len(p.args) {
		p.next()
	}
	switch {
	case p.r.Help:
		return Request{Help: true}, nil
	case p.bad != nil:
		return Request{}, p.bad
	case p.r.Version:
		return Request{Version: true}, nil
	case p.r.Command == "":
		return Request{}, &UsageError{"no command given: " + usage}
	case p.r.Commit == "":
		return Request{}, &UsageError{p.r.Command + " needs a commit: " + Name + " " + p.r.Command + " <commit>"}
	case p.r.DryRun && p.r.Yes:
		return Request{}, &UsageError{optDryRun + " and " + optYes + " exclude each other: preview with one, publish with the other"}
	}
	return p.r, nil
}

const usage = Name + " build <commit> | " + Name + " publish <commit> (--dry-run | --yes) | " + Name + " (--help | --version)"

type parser struct {
	args  []string
	i     int
	ended bool // -- seen
	seen  map[string]bool
	r     Request
	bad   *UsageError // the first wrong thing
}

func (p *parser) fail(format string, args ...any) {
	if p.bad == nil {
		p.bad = &UsageError{fmt.Sprintf(format, args...)}
	}
}

func (p *parser) next() {
	a := p.args[p.i]
	p.i++
	switch {
	case !p.ended && a == optEnd:
		p.ended = true
	case !p.ended && looksLikeOption(a):
		p.option(a)
	case p.r.Command == "":
		if !slices.Contains(commandNames(), a) {
			p.fail("unknown command %s; the commands are %s", strconv.Quote(a), strings.Join(commandNames(), ", "))
		}
		p.r.Command = a
	case p.r.Commit == "":
		p.r.Commit = a
	default:
		p.fail("%s takes one commit, and %s is one more argument", p.r.Command, strconv.Quote(a))
	}
}

func (p *parser) option(a string) {
	name, _, hasValue := strings.Cut(a, "=")
	o := lookup(name)
	switch {
	case o == nil:
		p.fail("unknown option %s; the options are %s", strconv.Quote(a), strings.Join(optionNames(), ", "))
		return
	case len(o.Commands) > 0 && !slices.Contains(o.Commands, p.r.Command):
		p.fail("option %s belongs to %s: write it after that command", o.Name, strings.Join(o.Commands, ", "))
		return
	case hasValue:
		p.fail("option %s is a switch and takes no value", o.Name)
		return
	case p.seen[o.Name] && o.Name != optHelp:
		p.fail("option %s is given twice", o.Name)
		return
	}
	p.seen[o.Name] = true
	switch o.Name {
	case optHelp:
		p.r.Help = true
	case optVersion:
		p.r.Version = true
	case optDryRun:
		p.r.DryRun = true
	case optYes:
		p.r.Yes = true
	}
}

// looksLikeOption: starts with "-", but not a lone "-" and not a number.
func looksLikeOption(a string) bool {
	if len(a) < 2 || a[0] != '-' {
		return false
	}
	_, err := strconv.ParseFloat(a, 64)
	return err != nil
}

func lookup(name string) *Option {
	for i := range Options {
		if name != optEnd && (Options[i].Name == name || Options[i].Short == name) {
			return &Options[i]
		}
	}
	return nil
}

func optionNames() []string {
	var names []string
	for _, o := range Options {
		if o.Short != "" {
			names = append(names, o.Short)
		}
		names = append(names, o.Name)
	}
	return names
}

func commandNames() []string {
	var names []string
	for _, c := range Commands {
		names = append(names, c.Name)
	}
	return names
}
