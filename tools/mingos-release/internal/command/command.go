// Package command is the release tool's command: its one definition
// (commands, options, exit codes), the parsing of a command line, the
// self-description --help prints, and the outputs.
//
// Every output is machine-readable — exactly one JSON object on stdout,
// nothing on stderr — and carries the tool's program and version.
package command

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-release/internal/guard"
)

// Name is the tool's program name, the "program" of every output.
const Name = "mingos-release"

// Exit codes beyond the shared 0, 1 and 2.
const (
	ExitFailed   = 3 // the command stopped before its end: the error object says why; stderr when stdout could not be written
	ExitInternal = 4 // a bug in the tool
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "built; the gate passed; the draft made; published, or it already was (the outcome says which); a dry run found every premise held; help or version printed"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "never from this tool: every command is one unit"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong"},
	{Code: ExitFailed, Name: "failed", Meaning: "the command stopped before its end: the error object's code says why; for draft and publish-draft its run lists every write call the run made on GitHub (empty when it wrote nothing there); or the result could not be written to stdout (stderr says why)"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in the tool"},
}

// The commands.
const (
	CmdBuild        = "build"
	CmdGuard        = "guard"
	CmdDraft        = "draft"
	CmdPublishDraft = "publish-draft"
)

// Command is one command of the tool.
type Command struct {
	Name        string   `json:"name"`
	Arguments   string   `json:"arguments"`
	Options     []string `json:"options"`
	Required    []string `json:"required"` // the options it cannot do without
	Description string   `json:"description"`
	Output      string   `json:"output"`
}

// Commands are the tool's commands.
var Commands = []Command{
	{Name: CmdBuild, Arguments: "<commit>: a full or short id, a branch or a tag of the main checkout (the repository of the working directory)",
		Options: []string{optOut}, Required: []string{},
		Description: "build the commit's release in a clean clone — the root and the installer for every system of the release, CGO_ENABLED=0 -trimpath -buildvcs=true, in an environment of its own (the caller's GOFLAGS and go env file do not reach go), then FORMAT and SHA256SUMS — check each program's build information, scan each program for the private list's words, /Users/, /home/ and this machine's home (FORMAT and SHA256SUMS hold none of the programs' bytes and are not scanned), start this machine's two programs for the release's version (both the same, three numbers, no suffix), and only then put the release in place of the release directory: --out's, else the fixed release directory, wholly; a failed build leaves the release directory as it was and nothing beside it; the main checkout is only read. With GITHUB_OUTPUT set (a hosted runner's step) it also appends tag=<tag> to that file",
		Output:      "commit (full id), tag (v and the programs' version), dir (the release directory), dir_base_from (the variable the cache base came from; \"option\" for --out), files [{name, size, sha256}] — every file it wrote"},
	{Name: CmdGuard, Arguments: "none", Options: []string{optStage, optCommit}, Required: []string{optStage, optCommit},
		Description: "the release workflow's gate, on a hosted runner: the run was triggered by the machine account (GITHUB_TRIGGERING_ACTOR: a rerun's own), it is on main (GITHUB_REF), for the draft stage the commit is the run's own (GITHUB_SHA), the commit is on the remote's main, and a run of .github/workflows/ci.yml on it has a job gate that succeeded in its latest attempt (a commit status or a check of another workflow or app named gate does not count) — in that order, read from GitHub only; it writes nothing",
		Output:      "stage, commit, ci_run (the id of that ci.yml run)"},
	{Name: CmdDraft, Arguments: "none", Options: []string{optCommit, optTag, optFrom}, Required: []string{optCommit, optTag, optFrom},
		Description: "make the draft of a release on GitHub, on a hosted runner: the run triggered by the machine account; --from holding exactly the release's files, SHA256SUMS vouching for each; the tag on no remote ref and no public release — all read before any write; then every draft of the tag deleted, one draft created on the full commit with a fixed page (title the tag, notes the tag, the commit and README's address), every file uploaded, and the draft read back: each file whole, its server fingerprint the one SHA256SUMS names, its title and notes the fixed page byte for byte, not a prerelease. It never makes a release public or the latest; GitHub makes the tag only when the draft is published. With GITHUB_OUTPUT set it also appends draft_id=<id> to that file",
		Output:      "commit, tag, draft_id, url, files [{name, size, sha256}] — the draft's files with the server's fingerprints. Every error object but a usage error carries run {wrote: [each write call the run made on GitHub, in order; one gh reported as failed ends in \"" + failedMark + "\" — it may still have taken effect]}"},
	{Name: CmdPublishDraft, Arguments: "none", Options: []string{optCommit, optDraftID, optSums, optDryRun, optYes}, Required: []string{optCommit, optDraftID, optSums},
		Description: "make public the draft he was shown, on a hosted runner, the run triggered by the machine account. Read first, in this order, and refused with no write: the draft public already, immutable, its tag on the commit, its files the SHA256SUMS whose sha256 is --sums — already_published, only read; the tag taken any other way — tag_taken; no run of .github/workflows/release.yml dispatched on main, titled \"draft <commit>\", green, every attempt triggered by the machine account, that handed over a draft id (artifact draft-id, file draft_id) — no_green_draft; --draft-id not handed over by such a run, or not the one draft of its tag, on the commit, holding exactly the release's ten files with the fingerprints its SHA256SUMS names, with the fixed page's title and notes, not a prerelease — draft_mismatch; that SHA256SUMS not the one of --sums — sums_mismatch; .github/workflows/ different between the commit and main's head — workflows_changed. Then one call: the draft public on its tag, the latest; the outcome is taken from the release read back (not a draft, immutable, the tag on the commit, its files the release's ten as SHA256SUMS names them — the same four that make already_published), never from the call's reply — read back public as published but its tag not there yet is publish_indeterminate, which a rerun settles; nothing more is written",
		Output:      "dry_run, outcome (published | already_published; a dry run's is what the run would report), release_id, tag, commit, immutable, url, files [{name, size, sha256}] as the server reports them; title, notes, prerelease and latest (null when the latest release could not be read) as read — reported, not judged: they stay editable on a published release. Every error object but a usage error carries run {wrote: […]}, as draft's"},
}

const (
	optHelp    = "--help"
	optVersion = "--version"
	optOut     = "--out"
	optStage   = "--stage"
	optCommit  = "--commit"
	optTag     = "--tag"
	optFrom    = "--from"
	optDraftID = "--draft-id"
	optSums    = "--sums"
	optDryRun  = "--dry-run"
	optYes     = "--yes"
	optEnd     = "--"
)

// Option is one option.
type Option struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Value       string   `json:"value,omitempty"` // the value's name; "" for a switch, which takes no value
	Commands    []string `json:"commands"`        // the commands it follows; empty: anywhere before --
	Description string   `json:"description"`
}

// Options lists every option. One that takes a value takes it as --k v or
// --k=v; a switch takes none.
var Options = []Option{
	{Name: optHelp, Short: "-h", Commands: []string{},
		Description: "print this description and exit 0; before or after a command, never after -- and never as an option's value"},
	{Name: optVersion, Commands: []string{},
		Description: "print the tool's identity (program, version, commit, modified) and exit 0"},
	{Name: optOut, Value: "DIR", Commands: []string{CmdBuild},
		Description: "the release directory to build into instead of the fixed one (relative to the working directory): not there yet (it is made) or empty; one holding anything is refused (out_not_empty)"},
	{Name: optStage, Value: "STAGE", Commands: []string{CmdGuard},
		Description: "the release workflow's stage: " + strings.Join(guard.Stages, " or ") + "; draft also needs the commit to be the run's own"},
	{Name: optCommit, Value: "COMMIT", Commands: []string{CmdGuard, CmdDraft, CmdPublishDraft},
		Description: "the commit, its full id: 40 lower-case hex digits"},
	{Name: optTag, Value: "TAG", Commands: []string{CmdDraft},
		Description: "the release's tag: v and three numbers, no suffix (v0.1.0) — build's tag"},
	{Name: optFrom, Value: "DIR", Commands: []string{CmdDraft},
		Description: "the release directory to upload (relative to the working directory): exactly FORMAT, SHA256SUMS and the eight programs"},
	{Name: optDraftID, Value: "ID", Commands: []string{CmdPublishDraft},
		Description: "the id of the draft he was shown, a positive number: what draft reported as draft_id"},
	{Name: optSums, Value: "SHA256", Commands: []string{CmdPublishDraft},
		Description: "the sha256 of the SHA256SUMS he was shown, 64 lower-case hex digits"},
	{Name: optDryRun, Commands: []string{CmdPublishDraft},
		Description: "read and check everything a run checks and write nothing on GitHub; a refusal is the run's, with its exit code"},
	{Name: optYes, Commands: []string{CmdPublishDraft},
		Description: "publish: the release becomes public, which cannot be taken back; without --dry-run or --yes publish-draft is refused (confirmation_required)"},
	{Name: optEnd, Commands: []string{},
		Description: "end of the options: what follows is an argument even when it starts with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Command       string
	Commit        string // build's argument, or --commit
	Out           string
	Stage         string
	Tag           string
	From          string
	DraftID       int64
	Sums          string
	DryRun, Yes   bool
}

// UsageError is a command line the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

const usage = Name + " build <commit> [--out DIR] | " + Name + " guard --stage STAGE --commit COMMIT | " +
	Name + " draft --commit COMMIT --tag TAG --from DIR | " + Name + " publish-draft --commit COMMIT --draft-id ID --sums SHA256 (--dry-run | --yes) | " +
	Name + " (--help | --version)"

// The forms of the values the definition alone judges.
var (
	fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Hex  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	positive   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// Parse reads the arguments after the program name. Options stand before
// or after the command and its argument, until --; --help anywhere there
// wins over everything else, then the first wrong thing, then --version.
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
	}
	if err := p.complete(); err != nil {
		return Request{}, err
	}
	return p.r, nil
}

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
	case p.r.Command == CmdBuild && p.r.Commit == "":
		p.r.Commit = a
	case p.r.Command == CmdBuild:
		p.fail("build takes one commit, and %s is one more argument", strconv.Quote(a))
	default:
		p.fail("%s takes no argument, only options, and %s is one", p.r.Command, strconv.Quote(a))
	}
}

func (p *parser) option(a string) {
	name, value, hasValue := strings.Cut(a, "=")
	o := lookup(name)
	switch {
	case o == nil:
		p.fail("unknown option %s; the options are %s", strconv.Quote(a), strings.Join(optionNames(), ", "))
		return
	case len(o.Commands) > 0 && !slices.Contains(o.Commands, p.r.Command):
		p.fail("option %s belongs to %s: write it after that command", o.Name, strings.Join(o.Commands, ", "))
		return
	case o.Value == "" && hasValue:
		p.fail("option %s is a switch and takes no value", o.Name)
		return
	case p.seen[o.Name] && o.Name != optHelp:
		p.fail("option %s is given twice", o.Name)
		return
	}
	p.seen[o.Name] = true
	if o.Value != "" && !hasValue {
		if p.i >= len(p.args) {
			p.fail("option %s needs a value: %s %s", o.Name, o.Name, o.Value)
			return
		}
		value = p.args[p.i]
		p.i++
	}
	switch o.Name {
	case optHelp:
		p.r.Help = true
	case optVersion:
		p.r.Version = true
	case optDryRun:
		p.r.DryRun = true
	case optYes:
		p.r.Yes = true
	case optOut:
		p.r.Out = value
	case optStage:
		p.r.Stage = value
	case optCommit:
		p.r.Commit = value
	case optTag:
		p.r.Tag = value
	case optFrom:
		p.r.From = value
	case optDraftID:
		p.r.DraftID, _ = strconv.ParseInt(value, 10, 64)
		if !positive.MatchString(value) || p.r.DraftID <= 0 {
			p.fail("%s %s is not a positive number", optDraftID, strconv.Quote(value))
		}
	case optSums:
		p.r.Sums = value
	}
}

// complete holds the request to what its command needs: its argument,
// its required options, and the form of their values.
func (p *parser) complete() error {
	r := p.r
	c := Commands[slices.IndexFunc(Commands, func(c Command) bool { return c.Name == r.Command })]
	if r.Command == CmdBuild && r.Commit == "" {
		return &UsageError{"build needs a commit: " + Name + " build <commit>"}
	}
	for _, o := range c.Required {
		if !p.seen[o] {
			return &UsageError{fmt.Sprintf("%s needs %s: %s", r.Command, strings.Join(c.Required, ", "), usage)}
		}
	}
	switch {
	case p.seen[optStage] && !slices.Contains(guard.Stages, r.Stage):
		return &UsageError{fmt.Sprintf("%s %s is no stage; the stages are %s", optStage, strconv.Quote(r.Stage), strings.Join(guard.Stages, ", "))}
	case p.seen[optCommit] && !fullCommit.MatchString(r.Commit):
		return &UsageError{fmt.Sprintf("%s %s is not a full commit id, 40 lower-case hex digits", optCommit, strconv.Quote(r.Commit))}
	case p.seen[optTag] && !contract.IsReleaseTag(r.Tag):
		return &UsageError{fmt.Sprintf("%s %s is not a release's tag: v and three numbers, no suffix", optTag, strconv.Quote(r.Tag))}
	case p.seen[optSums] && !sha256Hex.MatchString(r.Sums):
		return &UsageError{fmt.Sprintf("%s %s is not a sha256, 64 lower-case hex digits", optSums, strconv.Quote(r.Sums))}
	case r.DryRun && r.Yes:
		return &UsageError{optDryRun + " and " + optYes + " exclude each other: preview with one, publish with the other"}
	}
	return nil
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
