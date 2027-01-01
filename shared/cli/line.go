package cli

import (
	"errors"
	"flag"
	"io"
	"slices"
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
}

// Option is one option.
type Option struct {
	Name        string `json:"name"`                 // as it is typed: --from
	Value       string `json:"value,omitempty"`      // what its value is called; a word's option always takes one
	Optional    bool   `json:"optional,omitempty"`   // omit it or give a nonempty value
	CommaList   bool   `json:"comma_list,omitempty"` // repetitions add to the list
	Description string `json:"description"`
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
	Values        map[string]string // of the word's options, by name, those given
	Rest          []string          // from the first argument on that is no option
}

func parse(program string, words []Word, args []string) (Line, error) {
	line, err := ReadOptions(args, Word{})
	if err != nil {
		return line, WrongLine(program, "%v", err)
	}
	line, w, err := line.take(program, words)
	if err == nil && len(w.Actions) != 0 {
		line, w, err = line.take("mingos "+line.Word, w.Actions)
	}
	switch {
	case err != nil:
		return line, err
	case len(line.Rest) > 0:
		return line, WrongLine("mingos "+line.Word, "%s does not take %q", line.Word, line.Rest[0])
	case line.Argument == "" && w.Argument != "" && !line.Help && !line.Version:
		return line, WrongLine("mingos "+line.Word, "%s needs %s", line.Word, w.Argument)
	}
	return line, nil
}

func (line Line) take(command string, words []Word) (Line, Word, error) {
	if len(line.Rest) == 0 && (line.Help || line.Version) {
		return line, Word{}, nil
	}
	var names []string
	for _, w := range words {
		names = append(names, w.Name)
	}
	if len(line.Rest) == 0 {
		return line, Word{}, WrongLine(command, "no word given; the words are %s", strings.Join(names, ", "))
	}
	word := line.Rest[0]
	i := slices.Index(names, word)
	if i < 0 {
		return line, Word{}, WrongLine(command, "unknown word %q; the words are %s", word, strings.Join(names, ", "))
	}
	after, err := ReadOptions(line.Rest[1:], words[i])
	after.Word = strings.TrimPrefix(line.Word+" "+word, " ")
	after.Help, after.Version = after.Help || line.Help, after.Version || line.Version
	if err != nil {
		err = WrongLine("mingos "+after.Word, "%s: %v", after.Word, err)
	}
	return after, words[i], err
}

// ReadOptions reads the options args begin with, up to -- or the first
// argument that is none: every program's own and those of word. When word takes
// an argument it reads that too, and the options after it. The root calls it by
// itself, since what follows a word is the component's to read.
func ReadOptions(args []string, word Word) (Line, error) {
	line := Line{Values: map[string]string{}}
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // it would write what is wrong to stderr itself
	fs.BoolVar(&line.Help, "help", false, "")
	fs.BoolVar(&line.Help, "h", false, "")
	fs.BoolVar(&line.Version, "version", false, "")
	for _, o := range word.Options {
		fs.Func(strings.TrimPrefix(o.Name, "--"), "", func(value string) error {
			if o.Optional && value == "" {
				return errors.New("omit the option or give it a value")
			}
			if prior, given := line.Values[o.Name]; given {
				switch {
				case o.CommaList:
					value = prior + "," + value
				case o.Optional:
					return errors.New("give the option only once")
				}
			}
			line.Values[o.Name] = value
			return nil
		})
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
