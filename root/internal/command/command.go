// Package command is the root's command: its definition (options, exit
// codes, error codes), the parsing of a command line, the self-description
// --help prints, and forwarding a word to the component that claims it.
//
// The root only forwards and describes itself: it keeps no state, starts
// nothing but the claimed program, never reaches the network and knows no
// host. Every output is machine-readable — exactly one JSON object on
// stdout, nothing on stderr — and carries the root's identity.
package command

import (
	"strconv"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Name is the root's program name; outputs carry it in "program" so they
// are told apart from what a component prints after a forward.
const Name = "mingos"

// Exit codes of the root beyond the shared 0, 1 and 2. A forwarded word
// exits with the component's own code instead.
const (
	ExitFailed   = 3 // the root could not do what was asked: the error object's code says why, or stderr when stdout could not be written
	ExitInternal = 4 // a bug in the root
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "help or version printed; a forwarded word exits with its component's code"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "never from the root itself; a component may exit with it"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong, or no manifest claims the word while every manifest was read"},
	{Code: ExitFailed, Name: "failed", Meaning: "the word could not be forwarded (the error object's code says why), or the result could not be written to stdout (stderr says why)"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in the root"},
}

// Code is an error code of the root, the "code" of its error objects.
//
//mingos:enum
type Code string

// The root's error codes.
const (
	CodeUsage                   Code = "usage"
	CodeWordNotFound            Code = "word_not_found"
	CodeWordConflict            Code = "word_conflict"
	CodeComponentStartFailed    Code = "component_start_failed"
	CodeComponentsDirUnreadable Code = "components_dir_unreadable"
	CodeDispatchDepthExceeded   Code = "dispatch_depth_exceeded"
	CodeInternal                Code = "internal"
)

// HelpCommand shows the whole self-description.
const HelpCommand = Name + " --help"

// CodeInfo is what the self-description says about one error code: when
// it is reported and the next step for the caller.
type CodeInfo struct {
	Code    Code   `json:"code"`
	Meaning string `json:"meaning"`
	Hint    string `json:"hint"`
}

// CodeTable is the one table of the error codes: every Code has its row
// here, and --help lists it as it stands.
var CodeTable = []CodeInfo{
	{CodeUsage, "the command line is wrong (exit 2)",
		HelpCommand + " lists the options and the words"},
	{CodeWordNotFound, "no manifest claims the word: exit 2 when every manifest was read, 3 when a manifest set aside may be the one",
		HelpCommand + " lists the words and the manifests set aside; install the component that should claim the word, or reinstall one listed as broken"},
	{CodeWordConflict, "two or more components claim the word, which is not forwarded (exit 3)",
		"uninstall or reinstall one of the components named in details, so that one manifest claims the word"},
	{CodeComponentStartFailed, "the claimed program cannot be started: missing, not executable or not a program; its manifest is not judged broken (exit 3)",
		"reinstall the component named in details: its manifest points at a program that cannot be started"},
	{CodeComponentsDirUnreadable, "the components directory cannot be found or read; nothing is forwarded (exit 3)",
		"make the directory in details readable, or set " + basedir.VarHome + " (" + basedir.VarXDGDataHome + " also counts on Unix, " +
			basedir.VarLocalAppData + " alone on Windows) to an absolute path"},
	{CodeDispatchDepthExceeded, "forwarding would reach the depth limit: a component's program leads back to the root (exit 3)",
		"a component's program calls mingos again in a loop: check the manifests' programs with " + HelpCommand},
	{CodeInternal, "a bug in the root (exit 4)", crashHint},
}

// crashHint is the next step after a bug; the crash exit uses it as it is,
// so a bug is reported the same way even when CodeTable itself is wrong.
const crashHint = "report it at https://github.com/mingosx/mingos/issues with the message"

// hint is the next step for c.
func (c Code) hint() string {
	for _, row := range CodeTable {
		if row.Code == c {
			return row.Hint
		}
	}
	panic("command: error code without a row in CodeTable: " + string(c))
}

// Option is one option of the root's command line.
type Option struct {
	Name        string `json:"name"`
	Short       string `json:"short,omitempty"`
	Description string `json:"description"`
}

const optEnd = "--"

// Options lists every option the root takes; all are switches.
var Options = []Option{
	{Name: "--help", Short: "-h", Description: "print this description and exit 0; before a word it is the word's --help, passed to the component"},
	{Name: "--version", Description: "print the root's identity (program, version, commit, modified: see identity_fields) and exit 0; before a word it is the word's --version, passed to the component"},
	{Name: optEnd, Description: "end of the root's options: the next argument is the word, even one starting with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Word          string   // "" when none was given
	Args          []string // what the component gets after the word
}

// UsageError is a command line the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Parse reads the arguments after the program name. The root's options
// come before the word; the first argument that is not an option (or the
// one after --) is the word, and everything after it belongs to the
// component, untouched. --help and --version given before a word are moved
// behind it: `mingos --help w` is `mingos w --help`. Without a word, --help
// wins over everything else on the line, then a malformed option, then
// --version.
func Parse(args []string) (Request, error) {
	var r Request
	var moved []string
	var bad *UsageError
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if a == optEnd {
			i++
			break
		}
		if !looksLikeOption(a) {
			break
		}
		switch o := lookup(a); {
		case o != nil && o.Name == "--help":
			r.Help = true
			moved = append(moved, a)
		case o != nil && o.Name == "--version":
			r.Version = true
			moved = append(moved, a)
		case bad != nil: // the first malformed option is the one reported
		default:
			bad = &UsageError{unknownOption(a)}
		}
	}
	if i < len(args) {
		if bad != nil {
			return Request{}, bad
		}
		return Request{Word: args[i], Args: append(moved, args[i+1:]...)}, nil
	}
	switch {
	case r.Help:
		return Request{Help: true}, nil
	case bad != nil:
		return Request{}, bad
	case r.Version:
		return Request{Version: true}, nil
	}
	return Request{}, &UsageError{"no word given: mingos <word> [arguments...]"}
}

func unknownOption(a string) string {
	name, _, hasValue := strings.Cut(a, "=")
	if o := lookup(name); o != nil && hasValue {
		return "option " + o.Name + " is a switch and takes no value"
	}
	return "unknown option " + strconv.Quote(a) + "; the root's options are " + optionList()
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
		if Options[i].Name == name || (Options[i].Short != "" && Options[i].Short == name) {
			return &Options[i]
		}
	}
	return nil
}

// optionNames lists every spelling of every option.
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

func optionList() string { return strings.Join(optionNames(), ", ") }
