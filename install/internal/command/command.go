// Package command is the installer's command: its one definition (words,
// options, exit codes), the parsing of a command line, the
// self-description --help prints, and the outputs.
//
// Every output is machine-readable — exactly one JSON object on stdout,
// nothing on stderr — and carries the installer's identity.
package command

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// Exit codes beyond the shared 0, 1 and 2.
const (
	ExitFailed   = 3 // the word was not carried out: the error object's code says why, or stderr when stdout could not be written
	ExitInternal = 4 // a bug in the installer
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "done, or it already was (the outcome says which); help or version printed"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "never from the installer"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong"},
	{Code: ExitFailed, Name: "failed", Meaning: "the word was not carried out (the error object's code says why), or the result could not be written to stdout (stderr says why)"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in the installer"},
}

// The words.
const (
	WordInstall   = "install"
	WordUninstall = "uninstall"
)

// Word is one word of the installer, the same in its manifest.
type Word struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Options     []string `json:"options"`
	Arguments   string   `json:"arguments"`
}

// Words are the installer's words; its manifest claims exactly these.
var Words = []Word{
	{Name: WordInstall, Options: []string{optFrom, optDryRun},
		Description: "put the root on PATH and this installer beside it from a release directory, or replace both with that release's build; the same build again changes nothing",
		Arguments:   "none yet: a later version takes the name of a component to install"},
	{Name: WordUninstall, Options: []string{},
		Description: "remove what the install record says the installer put down, and nothing else",
		Arguments:   "none"},
}

// ManifestWords are the words as the manifest lists them.
func ManifestWords() []contract.Word {
	var out []contract.Word
	for _, w := range Words {
		out = append(out, contract.Word{Name: w.Name, Description: w.Description})
	}
	return out
}

// Option is one option.
type Option struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Value       string   `json:"value,omitempty"` // the value's name; "" for a switch, which takes no value
	Words       []string `json:"words"`           // the words it follows; empty: it may stand anywhere before --
	Description string   `json:"description"`
}

const (
	optHelp    = "--help"
	optVersion = "--version"
	optFrom    = "--from"
	optDryRun  = "--dry-run"
	optEnd     = "--"
)

// Options lists every option.
var Options = []Option{
	{Name: optHelp, Short: "-h", Words: []string{},
		Description: "print this description and exit 0; before or after a word, never as an option's value or after --"},
	{Name: optVersion, Words: []string{},
		Description: "print the installer's identity (program, version, commit, modified) and exit 0; before or after a word"},
	{Name: optFrom, Value: "DIR", Words: []string{WordInstall},
		Description: "the release directory to install from, once; relative to the working directory; without it the one the install record names. --from=DIR is the same"},
	{Name: optDryRun, Words: []string{WordInstall},
		Description: "write nothing, take no lock: report what the install would write and what it would say now (a snapshot; the run's own result counts)"},
	{Name: optEnd, Words: []string{},
		Description: "end of the options: what follows is an argument even when it starts with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Word          string
	From          string // "" when not given
	DryRun        bool
}

// UsageError is a command line the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Parse reads the arguments after the program name. Options stand before
// or after the word, until --; --help anywhere there wins over everything
// else on the line, then the first wrong thing, then --version. With a
// usage error the request still holds the word, when one was given.
func Parse(args []string) (Request, error) {
	p := parser{args: args}
	for p.i < len(p.args) {
		p.next()
	}
	switch {
	case p.r.Help:
		return Request{Help: true}, nil
	case p.bad != nil:
		return Request{Word: p.r.Word}, p.bad
	case p.r.Version:
		return Request{Version: true}, nil
	case p.r.Word == "":
		return Request{}, &UsageError{"no word given: " + program.Name + " <" + strings.Join(wordNames(), " | ") + "> [options]"}
	}
	return p.r, nil
}

type parser struct {
	args    []string
	i       int
	ended   bool // -- seen
	fromSet bool
	r       Request
	bad     *UsageError // the first wrong thing
}

func (p *parser) fail(format string, args ...any) {
	if p.bad == nil {
		p.bad = &UsageError{fmt.Sprintf(format, args...)}
	}
}

// next reads one argument, and the value after an option that takes one.
func (p *parser) next() {
	a := p.args[p.i]
	p.i++
	switch {
	case !p.ended && a == optEnd:
		p.ended = true
	case !p.ended && looksLikeOption(a):
		p.option(a)
	case p.r.Word == "":
		if !slices.Contains(wordNames(), a) {
			p.fail("unknown word %s; the words are %s", strconv.Quote(a), strings.Join(wordNames(), ", "))
		}
		p.r.Word = a
	default:
		p.fail("%s takes no argument: %s", p.r.Word, strconv.Quote(a))
	}
}

func (p *parser) option(a string) {
	name, value, hasValue := strings.Cut(a, "=")
	o := lookup(name)
	switch {
	case o == nil:
		p.fail("unknown option %s; the options are %s", strconv.Quote(a), strings.Join(optionNames(), ", "))
		return
	case len(o.Words) > 0 && !slices.Contains(o.Words, p.r.Word):
		p.fail("option %s belongs to %s: write it after that word", o.Name, strings.Join(o.Words, ", "))
		return
	case o.Value == "" && hasValue:
		p.fail("option %s is a switch and takes no value", o.Name)
		return
	case o.Value != "" && !hasValue && p.i >= len(p.args):
		p.fail("option %s needs a value: %s %s", o.Name, o.Name, o.Value)
		return
	case o.Value != "" && !hasValue:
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
	case optFrom:
		switch {
		case p.fromSet:
			p.fail("option %s is given twice", optFrom)
		case value == "":
			p.fail("option %s needs a directory, not an empty value", optFrom)
		}
		p.fromSet, p.r.From = true, value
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

func wordNames() []string {
	var names []string
	for _, w := range Words {
		names = append(names, w.Name)
	}
	return names
}
