package cli

import (
	"errors"
	"flag"
	"io"
	"slices"
	"strconv"
	"strings"
)

// A Word with Actions needs one of them. Its argument and options belong
// to that action. Otherwise the word takes them itself.
type Word struct {
	Actions     []Word   `json:"actions,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Argument    string   `json:"argument,omitempty"` // "" when it takes none; there is no second and no optional one
	Options     []Option `json:"options,omitempty"`
	// Default makes the word the one a bare mingos at a terminal stands for.
	Default bool `json:"default,omitempty"`
}

// Option is one option.
type Option struct {
	Name        string            `json:"name"`               // as it is typed: --from
	Value       string            `json:"value,omitempty"`    // what its value is called; a word's option always takes one
	Optional    bool              `json:"optional,omitempty"` // omit it or give a nonempty value
	Missing     func(Line) *Error `json:"-"`                  // a more helpful usage error for a missing required option
	Description string            `json:"description"`
}

// options are those of every program, before or after the word.
var options = []Option{
	{Name: "--help", Description: "print this description and exit 0; -h is the same"},
	{Name: "--version", Description: "print the identity (program, version, commit, modified) and exit 0"},
}

// Line is a command line read.
type Line struct {
	Word          string // the word and, if it has one, the action, separated by a space
	Argument      string // the word's
	Help, Version bool
	Values        map[string]string // options given, by name
	Rest          []string          // from the first argument on that is no option
}

func parse(command string, words []Word, args []string) (Line, error) {
	line, err := ReadOptions(args)
	if err != nil {
		return line, WrongLine(command, "%v", err)
	}
	w := Word{Actions: words}
	for line.Word == "" || len(w.Actions) > 0 {
		if len(line.Rest) == 0 && (line.Help || line.Version) {
			return line, nil
		}
		var names []string
		for _, word := range w.Actions {
			names = append(names, word.Name)
		}
		if len(line.Rest) == 0 {
			return line, WrongLine(command, "no word given; the words are %s", strings.Join(names, ", "))
		}
		i := slices.Index(names, line.Rest[0])
		if i < 0 {
			return line, WrongLine(command, "unknown word %q; the words are %s", line.Rest[0], strings.Join(names, ", "))
		}
		w = w.Actions[i]
		line.Word = strings.TrimPrefix(line.Word+" "+w.Name, " ")
		command = "mingos " + line.Word
		line, err = line.read(line.Rest[1:], w)
		if err != nil {
			return line, WrongLine(command, "%s: %v", line.Word, err)
		}
	}
	switch {
	case len(line.Rest) > 0:
		return line, WrongLine(command, "%s does not take %q", line.Word, line.Rest[0])
	case line.Help || line.Version:
		return line, nil
	case line.Argument == "" && w.Argument != "":
		return line, WrongLine(command, "%s needs %s", line.Word, w.Argument)
	}
	for _, o := range w.Options {
		if !o.Optional && line.Values[o.Name] == "" {
			if o.Missing != nil {
				return line, o.Missing(line)
			}
			return line, WrongLine(command, "%s needs %s %s", line.Word, o.Name, o.Value)
		}
	}
	return line, nil
}

// ReadOptions stops at the first word. Its options belong to the component.
func ReadOptions(args []string) (Line, error) {
	return Line{Values: map[string]string{}}.read(args, Word{})
}

func (line Line) read(args []string, word Word) (Line, error) {
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // it would write what is wrong to stderr itself
	option := func(name string, dst *bool) func(string) error {
		return func(value string) (err error) {
			switch {
			case value == "":
				return errors.New("give the option a value")
			case line.Values[name] != "":
				return errors.New("give the option only once")
			case dst != nil:
				if *dst, err = strconv.ParseBool(value); err != nil {
					return errors.New("parse error")
				}
			}
			line.Values[name] = value
			return nil
		}
	}
	fs.BoolFunc("help", "", option("--help", &line.Help))
	fs.BoolFunc("h", "", option("--help", &line.Help))
	fs.BoolFunc("version", "", option("--version", &line.Version))
	for _, o := range word.Options {
		fs.Func(strings.TrimPrefix(o.Name, "--"), "", option(o.Name, nil))
	}
	err := fs.Parse(args)
	line.Rest = fs.Args()
	read := len(args) - len(line.Rest)
	ended := read > 0 && args[read-1] == "--" // what follows is no option, whatever it looks like
	if err == nil && word.Argument != "" && len(line.Rest) > 0 {
		line.Argument, line.Rest = line.Rest[0], line.Rest[1:]
		if !ended {
			err = fs.Parse(line.Rest)
			line.Rest = fs.Args()
		}
	}
	return line, err
}

// WrongLine is the error for a wrong command line, whether its definition
// rejects it or the word itself. command is what is typed before --help to be
// told what is right: for a word, "mingos <word>".
func WrongLine(command, format string, args ...any) *Error {
	e := codeUsage.Fail(nil, format, args...)
	e.Hint = command + " " + e.Hint
	return e
}
