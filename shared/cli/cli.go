// Package cli is the shell every mingos program runs in: what the program
// says about itself, its exit codes and error codes, the one JSON object it
// writes, its options by name, and a top level that turns a crash into an
// error like any other.
//
// The words, the error codes, the help and the parsing of a command line are
// each program's own.
package cli

import (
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
	ExitOK        = 0
	ExitAttention = 1
	ExitUsage     = 2 // judged from the command definition alone
	ExitFailed    = 3
	ExitInternal  = 4
)

// Exit is what a program's self-description says about one exit code.
type Exit struct {
	Code    int    `json:"code"`
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}

// Exits are the exit codes, as every self-description lists them.
var Exits = []Exit{
	{ExitOK, "ok", "done, or it already was; help or version printed"},
	{ExitAttention, "attention", "done, and the result needs the caller, or only part was done"},
	{ExitUsage, "usage", "the command line is wrong"},
	{ExitFailed, "failed", "not done (the error object's code says why), or the result could not be written to stdout (stderr says why)"},
	{ExitInternal, "internal", "a bug in the program"},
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

// Error is the error object: a code, one line of explanation and the next
// step. Details carries what the code's meaning says it does.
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

// Output is where a program writes the one JSON object of a call.
type Output struct {
	Identity Identity
	Stdout   io.Writer
	Stderr   io.Writer // only for what stdout did not take
}

// Done writes result, which carries the identity, and returns the exit code.
func (o Output) Done(result any) int { return o.write(ExitOK, result) }

// Fail writes err, an *Error, with the identity, and returns exit.
func (o Output) Fail(exit int, err error) int {
	var e *Error
	if !errors.As(err, &e) {
		panic(fmt.Sprintf("an error without a code: %v", err))
	}
	return o.write(exit, struct {
		*Error
		Identity
	}{e, o.Identity})
}

// write writes v on one line and returns exit. A reader gone away changes
// nothing: the call ended as it did. Any other failed write is a failure —
// what happened never reached the caller — told on stderr, the one channel
// left. This is not encoding/json/v2, which refuses text that is not UTF-8:
// an error repeats what the caller typed, whatever it is.
func (o Output) write(exit int, v any) int {
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("cli: unencodable output %T: %v", v, err))
	}
	if _, err := o.Stdout.Write(append(data, '\n')); err != nil && !isBrokenPipe(err) {
		fmt.Fprintf(o.Stderr, "%s: writing the result to stdout failed: %v\n", o.Identity.Program, err)
		return ExitFailed
	}
	return exit
}

// Main runs a program and exits with the code run returns; run is given what
// go build recorded about the program. A panic is written as an error
// without a stack. It also keeps the runtime from killing the process on a
// broken pipe, so that a write reports it.
func Main(program string, run func(build *debug.BuildInfo) int) {
	catchBrokenPipeSignal()
	build, _ := debug.ReadBuildInfo()
	os.Exit(guarded(Output{NewIdentity(program, build), os.Stdout, os.Stderr}, func() int { return run(build) }))
}

func guarded(o Output, run func() int) (exit int) {
	defer func() {
		if v := recover(); v != nil {
			exit = o.Fail(ExitInternal, Internal.Fail(nil, "%s crashed: %v", o.Identity.Program, v))
		}
	}()
	return run()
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
