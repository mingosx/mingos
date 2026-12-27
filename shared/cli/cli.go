// Package cli is the shell every mingos program runs in: what the program
// says about itself, its exit codes and error codes, the one result it writes
// (a JSON object, or words when a person reads it at a terminal), its options
// by name, and a top level that turns a crash into an error like any other.
//
// The words, the error codes, the help and the parsing of a command line are
// each program's own.
package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// Version is the version every mingos program carries.
const Version = "0.3.0"

// Identity is what every output of a program says about the program itself;
// --version prints it alone.
type Identity struct {
	Program  string `json:"program"`
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit it was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// Human is the identity in words: the version, and enough of the commit to
// tell the build by.
func (id Identity) Human() string {
	if id.Commit == "" {
		return id.Program + " " + id.Version
	}
	return id.Program + " " + id.Version + " (" + id.Commit[:min(7, len(id.Commit))] + ")"
}

// NewIdentity is the identity of program, built as build says: go build
// -buildvcs=true records the commit and whether the tree was modified. A
// build without it records neither, and the identity then says it does not
// know, not that the tree was clean.
func NewIdentity(program string, build *debug.BuildInfo) Identity {
	id := Identity{Program: program, Version: Version}
	if build == nil {
		return id
	}
	for _, s := range build.Settings {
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

// The exit codes of every program.
const (
	ExitOK       = 0
	ExitUsage    = 2 // judged from the command definition alone
	ExitFailed   = 3
	ExitInternal = 4
)

// Exit is what a program's self-description says about one exit code.
type Exit struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

// Exits are the exit codes, as every self-description lists them.
var Exits = []Exit{
	{ExitOK, "done, or it already was; help or version printed"},
	{ExitUsage, "the command line is wrong"},
	{ExitFailed, "not done (the error object's code says why), or the result could not be written to stdout (stderr says why)"},
	{ExitInternal, "a bug in the program"},
}

// Code is one error code: when it is reported and the caller's next step.
type Code struct {
	Code    string `json:"code"`
	Meaning string `json:"meaning"`
	Hint    string `json:"hint"`
}

// Codes are a program's error codes, as its self-description lists them.
type Codes []Code

// Add lists a code and returns it: one that can be reported is listed.
func (cs *Codes) Add(code, meaning, hint string) Code {
	c := Code{code, meaning, hint}
	*cs = append(*cs, c)
	return c
}

// Internal is the code of a crash, every program's.
var Internal = Code{"internal", "a bug in the program (exit 4)",
	"report it at https://github.com/mingosx/mingos/issues with the message"}

// Error is the error object: a code, one line of explanation, the next step,
// and in Details what a program can use of the case, nil when there is none.
type Error struct {
	Type    string `json:"type"` // always "error"
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
	Details any    `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Fail is an error of code c.
func (c Code) Fail(details any, format string, args ...any) *Error {
	return &Error{Type: "error", Code: c.Code, Message: fmt.Sprintf(format, args...), Hint: c.Hint, Details: details}
}

// ByHand is what the description of every command says of its output.
const ByHand = "People run this by hand too: when stdout is a terminal, the same result is words, how it ended last, and an error is on stderr. Anywhere else, one JSON object on stdout, stderr silent"

// Output is where a program writes the one result of a call, and the
// identity it carries.
type Output struct {
	Identity Identity
	Stdout   io.Writer
	Stderr   io.Writer // for what stdout did not take, and for a person's errors
	Terminal bool      // stdout is a terminal: a person reads it
	Word     string    // the word being carried out, once it is known
}

// Done writes result, which carries the identity, and returns the exit code.
// Human is the same result in words, without a newline at the end.
func (o Output) Done(result interface{ Human() string }) int {
	if o.Terminal {
		return o.write(ExitOK, []byte(result.Human()))
	}
	return o.writeJSON(ExitOK, result)
}

// Fail writes err with the identity and returns exit. An err that is no *Error
// has no code: that is a bug, and is told as one.
func (o Output) Fail(exit int, err error) int {
	e, is := errors.AsType[*Error](err)
	if !is {
		exit, e = ExitInternal, Internal.Fail(nil, "%v", err)
	}
	if o.Terminal {
		fmt.Fprintf(o.Stderr, "fatal: %s\nhint: %s\n    %s  %s\n✗ the %s did not finish\n",
			e.Message, e.Hint, o.Identity.Human(), e.Code, cmp.Or(o.Word, "command"))
		return exit
	}
	return o.writeJSON(exit, struct {
		*Error
		Identity
	}{e, o.Identity})
}

// writeJSON writes v on one line and returns exit. This is not encoding/json/v2,
// which refuses text that is not UTF-8: an error repeats what the caller
// typed, whatever it is.
func (o Output) writeJSON(exit int, v any) int {
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("cli: unencodable output %T: %v", v, err))
	}
	return o.write(exit, data)
}

// write writes data and a newline to stdout and returns exit. A reader gone
// away changes nothing: the call ended as it did. Any other failed write is a
// failure — what happened never reached the caller — told on stderr, the one
// channel left.
func (o Output) write(exit int, data []byte) int {
	if _, err := o.Stdout.Write(append(data, '\n')); err != nil && !isBrokenPipe(err) {
		fmt.Fprintf(o.Stderr, "%s: writing the result to stdout failed: %v\n", o.Identity.Program, err)
		return ExitFailed
	}
	return exit
}

// Main runs a program and exits with the code run returns; run is given
// where the program answers. A panic is written there as an error without a
// stack. It also keeps the runtime from killing the process on a broken pipe,
// so that a write reports it.
func Main(program string, run func(Output) int) {
	catchBrokenPipeSignal()
	build, _ := debug.ReadBuildInfo()
	o := Output{Identity: NewIdentity(program, build), Stdout: os.Stdout, Stderr: os.Stderr, Terminal: isTerminal(os.Stdout)}
	os.Exit(guarded(o, func() int { return run(o) }))
}

func guarded(o Output, run func() int) (exit int) {
	defer func() {
		if v := recover(); v != nil {
			exit = o.Fail(ExitInternal, Internal.Fail(nil, "%s crashed: %v", o.Identity.Program, v))
		}
	}()
	return run()
}

// HumanHelp is a program's help at a terminal: what it is, its words as pairs
// of a name and what it does, and the line that installs or updates mingos.
func HumanHelp(about, usage string, words [][2]string) string {
	s := about + "\n\nusage: " + usage + "\n\n"
	for _, w := range words {
		s += fmt.Sprintf("  %-10s %s\n", w[0], w[1])
	}
	return s + "\ninstall or update: " + InstallLine
}

// Option is one option of a program's command line.
type Option struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Value       string   `json:"value,omitempty"` // the value's name; "" for a switch, which takes no value
	Words       []string `json:"words,omitempty"` // the words it follows; none: it belongs to no word
	Description string   `json:"description"`
}

// The options every program has.
const (
	OptHelp    = "--help" // and -h
	OptVersion = "--version"
	OptEnd     = "--" // what follows is no option
)

// Options are the options of a program.
type Options []Option

// Find is the option spelled name, nil when there is none. OptEnd is not
// found: it stands alone, and in --=x it is no option's name.
func (opts Options) Find(name string) *Option {
	for i := range opts {
		if o := &opts[i]; name != OptEnd && (o.Name == name || o.Short != "" && o.Short == name) {
			return o
		}
	}
	return nil
}

// Names lists every spelling of every option.
func (opts Options) Names() []string {
	var names []string
	for _, o := range opts {
		if o.Short != "" {
			names = append(names, o.Short)
		}
		names = append(names, o.Name)
	}
	return names
}

// LooksLikeOption: starts with "-", but not a lone "-" and not a number.
func LooksLikeOption(a string) bool {
	if !strings.HasPrefix(a, "-") || a == "-" {
		return false
	}
	_, err := strconv.ParseFloat(a, 64)
	return err != nil
}
