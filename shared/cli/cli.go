// Package cli is the shell every mingos program runs in: what the program
// says about itself, --help included, the parsing of its command line, its exit
// codes and error codes, the one result it writes (a JSON object, or words when
// a person reads it at a terminal), and a top level that turns a crash into an
// error like any other.
//
// A program gives its words with their options and descriptions, and its own
// error codes.
package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"unicode/utf16"
)

// Version is the version every mingos program carries.
const Version = "0.4.0"

// Product is the product's name, as the Claude Code plugin goes by it, and what
// the panel shows at its top; the command is called mingos only for now.
const Product = "luban"

// Identity is what every output of a program says about the program itself;
// --version prints it alone. By Program the root's output is told apart from a
// component's. Whoever reads it ignores fields it does not know.
type Identity struct {
	Program  string `json:"program"`
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit it was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// String is the identity in words: the version, and enough of the commit to
// tell the build by. It is not called Human, or every result, which embeds the
// identity, would pass for one that has words of its own.
func (id Identity) String() string {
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

// exits are the exit codes, as every self-description lists them.
var exits = []Exit{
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

// The codes any program may report: usage (WrongLine) and internal every one
// does, the others a program that lists them.
var (
	codeUsage = Code{"usage", "the command line is wrong",
		"--help lists the words and their options; an argument that starts with - goes after --"}
	codeInternal = Code{"internal", "a bug in the program",
		"report it at https://github.com/mingosx/mingos/issues with the whole answer"}
	CodeBaseDirUnknown = Code{"base_dir_unknown", "a base directory cannot be found: the environment variable the message names is unset or not an absolute path; nothing was written",
		"set the variable the message names to an absolute path, then run the same command"}
	CodeIOFailed = Code{"io_failed", "reading or writing the file system failed, or what a file holds cannot be understood (details: path, error)",
		"fix what the message says about that path, then run the same command"}
)

// BaseDirUnknown is the error for what package basedir, or a path built on it,
// failed with.
func BaseDirUnknown(err error) *Error {
	return CodeBaseDirUnknown.Fail(map[string]string{"error": err.Error()}, "no base directory: %v", err)
}

// IOFailed is the error for op, "reading" say, that failed on the file at path.
func IOFailed(op, path string, err error) *Error {
	return CodeIOFailed.Fail(map[string]string{"path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}

// Error is the error object: a code, an explanation, the next step, and in
// Details what a program can use of the case, nil when there is none.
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

// Headings head the lines of a failure a person reads, for a program that
// tells it in another language; the zero value is English.
type Headings struct {
	Fatal, Hint string
	Failed      string // the whole last line
}

// Output is where a program writes the one result of a call, and the
// identity it carries.
type Output struct {
	Identity Identity
	Stdout   io.Writer
	Stderr   io.Writer // for what stdout did not take, and for a person's errors
	Terminal bool      // stdout is a terminal: a person reads it
	Word     string    // the word being carried out, once it is known
	Headings Headings  // of a failure a person reads
}

// Result is what came of a call: its JSON, which carries the identity, and
// Human, the same in words, without a newline at the end.
type Result interface{ Human() string }

// Done writes result and returns the exit code.
func (o Output) Done(result Result) int {
	if o.Terminal {
		return o.write(ExitOK, []byte(result.Human()+"\n"))
	}
	return o.writeJSON(ExitOK, result)
}

// Version answers --version.
func (o Output) Version() int { return o.Done(versionOut{o.Identity}) }

type versionOut struct{ Identity }

func (v versionOut) Human() string { return v.String() }

// Fail writes err with the identity and returns exit. An err that is no *Error
// has no code: that is a bug, and is told as one.
func (o Output) Fail(exit int, err error) int {
	e, is := errors.AsType[*Error](err)
	if !is {
		exit, e = ExitInternal, codeInternal.Fail(nil, "%v", err)
	}
	if o.Terminal {
		h := o.Headings
		if h == (Headings{}) {
			h = Headings{"fatal: ", "hint: ", "✗ the " + cmp.Or(o.Word, "command") + " did not finish"}
		}
		fmt.Fprintf(o.Stderr, "%s%s\n%s%s\n    %s  %s\n%s\n", h.Fatal, e.Message, h.Hint, e.Hint, o.Identity, e.Code, h.Failed)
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
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false) // else <word> comes out as \u003cword\u003e
	if err := enc.Encode(v); err != nil {
		panic(fmt.Sprintf("cli: unencodable output %T: %v", v, err))
	}
	// Windows PowerShell 5.1 reads pipes in the local code page.
	var ascii bytes.Buffer
	for _, r := range line.String() {
		if r <= '~' {
			ascii.WriteByte(byte(r))
			continue
		}
		for _, unit := range utf16.AppendRune(nil, r) {
			fmt.Fprintf(&ascii, `\u%04x`, unit)
		}
	}
	return o.write(exit, ascii.Bytes())
}

// write writes data to stdout and returns exit. A failed write is a failure —
// what happened never reached the caller — told on stderr, the one channel left.
func (o Output) write(exit int, data []byte) int {
	if _, err := o.Stdout.Write(data); err != nil {
		fmt.Fprintf(o.Stderr, "%s: writing the result to stdout failed: %v\n", o.Identity.Program, err)
		return ExitFailed
	}
	return exit
}

// Main runs a program and exits with the code run returns; run is given
// where the program answers. A panic is written there as an error, its
// stack in the details.
func Main(program string, run func(Output) int) {
	build, _ := debug.ReadBuildInfo()
	o := Output{Identity: NewIdentity(program, build), Stdout: os.Stdout, Stderr: os.Stderr, Terminal: isTerminal(os.Stdout)}
	os.Exit(guarded(o, func() int { return run(o) }))
}

func guarded(o Output, run func() int) (exit int) {
	defer func() {
		if v := recover(); v != nil {
			exit = o.Fail(ExitInternal, codeInternal.Fail(map[string]string{"stack": string(debug.Stack())}, "%s crashed: %v", o.Identity.Program, v))
		}
	}()
	return run()
}
