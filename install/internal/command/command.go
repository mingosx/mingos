// Package command is the installer's command: its one definition (words,
// options), the parsing of a command line, the self-description --help
// prints, and carrying out a word.
//
// People run it by hand too. Every output carries the installer's identity and
// is one JSON object on stdout, nothing on stderr unless stdout takes none; at
// a terminal it is the same in words (Human; package cli for the errors).
package command

import (
	"slices"
	"strings"

	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// Words are the installer's words, from its contract, which the manifest is
// written from too.
var Words = []contract.Word{installcontract.Install, installcontract.Uninstall}

const optFrom = "--from"

// Options lists every option.
var Options = cli.Options{
	{Name: cli.OptHelp, Short: "-h",
		Description: "print this description and exit 0; before or after a word, never as an option's value or after --"},
	{Name: cli.OptVersion,
		Description: "print the installer's identity (program, version, commit, modified) and exit 0; before or after a word"},
	{Name: optFrom, Value: "DIR", Words: []string{installcontract.Install.Name},
		Description: "the release directory to install from, needed, once; relative to the working directory. --from=DIR is the same"},
	{Name: cli.OptEnd,
		Description: "end of the options: what follows is an argument even when it starts with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Word          string
	From          string // "" when the word takes none
}

// Parse reads the arguments after the program name. Options stand before
// or after the word, until --; --help anywhere there wins over everything
// else on the line, then the first wrong thing, then --version.
func Parse(args []string) (Request, error) {
	p := parser{args: args}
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
	case p.r.Word == "":
		return Request{}, wrong("no word given: %s <%s> [options]", installcontract.Name, strings.Join(wordNames(), " | "))
	case p.r.Word == installcontract.Install.Name && !p.fromSet:
		e := wrong("%s needs a release directory: %s DIR", p.r.Word, optFrom)
		e.Hint = "run " + cli.InstallLine // it downloads a release and names it
		return Request{}, e
	}
	return p.r, nil
}

type parser struct {
	args    []string
	i       int
	ended   bool // -- seen
	fromSet bool
	r       Request
	bad     error // the first wrong thing
}

func (p *parser) fail(format string, args ...any) {
	if p.bad == nil {
		p.bad = wrong(format, args...)
	}
}

// wrong is the error for a command line the definition alone rejects.
func wrong(format string, args ...any) *cli.Error {
	return program.CodeUsage.Fail(map[string]any{"words": wordNames(), "options": Options.Names()}, format, args...)
}

// next reads one argument, and the value after an option that takes one.
func (p *parser) next() {
	a := p.args[p.i]
	p.i++
	switch {
	case !p.ended && a == cli.OptEnd:
		p.ended = true
	case !p.ended && cli.LooksLikeOption(a):
		p.option(a)
	case p.r.Word == "":
		if !slices.Contains(wordNames(), a) {
			p.fail("unknown word %q; the words are %s", a, strings.Join(wordNames(), ", "))
		}
		p.r.Word = a
	default:
		p.fail("%s takes no argument: %q", p.r.Word, a)
	}
}

func (p *parser) option(a string) {
	name, value, hasValue := strings.Cut(a, "=")
	o := Options.Find(name)
	switch {
	case o == nil:
		p.fail("unknown option %q; the options are %s", a, strings.Join(Options.Names(), ", "))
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
	case cli.OptHelp:
		p.r.Help = true
	case cli.OptVersion:
		p.r.Version = true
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

func wordNames() []string {
	var names []string
	for _, w := range Words {
		names = append(names, w.Name)
	}
	return names
}
