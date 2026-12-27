// Package command is the root's command: its definition (options, error
// codes), the parsing of a command line, the self-description --help prints,
// and forwarding a word to the component that claims it.
//
// The root only forwards and describes itself: it keeps no state, starts
// nothing but the claimed program, never reaches the network and knows no
// host but, for its help, README's line. People run it by hand too. Every
// output carries the root's identity and is one JSON object on stdout, nothing
// on stderr unless stdout takes none; at a terminal it is the same in words
// (Human; package cli for the errors).
package command

import (
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Name is the root's program name; outputs carry it in "program" so they
// are told apart from what a component prints after a forward.
const Name = "mingos"

// helpCommand shows the whole self-description.
const helpCommand = Name + " --help"

// Codes are the root's error codes, beside cli.Internal.
var Codes cli.Codes

var (
	CodeUsage = Codes.Add("usage", "the command line is wrong (exit 2)",
		helpCommand+" lists the options and the words")
	CodeWordNotFound = Codes.Add("word_not_found", "no manifest claims the word: exit 2 when every manifest was read, 3 when a manifest set aside may be the one",
		helpCommand+" lists the words and the manifests set aside; install the component that should claim the word, or reinstall one listed as broken")
	CodeWordConflict = Codes.Add("word_conflict", "two or more components claim the word, which is not forwarded (exit 3)",
		"uninstall or reinstall one of those components, so that one manifest claims the word")
	CodeComponentStartFailed = Codes.Add("component_start_failed", "the claimed program cannot be started: missing, not executable or not a program; its manifest is not judged broken (exit 3)",
		"reinstall that component: its manifest points at a program that cannot be started")
	CodeComponentsDirUnreadable = Codes.Add("components_dir_unreadable", "the components directory cannot be found or read; nothing is forwarded (exit 3)",
		"make the components directory readable, or set "+basedir.VarHome+" ("+basedir.VarUserProfile+" on Windows) to an absolute path")
	CodeDispatchDepthExceeded = Codes.Add("dispatch_depth_exceeded", "forwarding would reach the depth limit: a component's program leads back to the root (exit 3)",
		"a component's program calls mingos again in a loop: check the manifests' programs with "+helpCommand)
)

// Options lists every option the root takes; all are switches.
var Options = cli.Options{
	{Name: cli.OptHelp, Short: "-h", Description: "print this description and exit 0; before a word it is the word's --help, passed to the component"},
	{Name: cli.OptVersion, Description: "print the root's identity (program, version, commit, modified) and exit 0; before a word it is the word's --version, passed to the component"},
	{Name: cli.OptEnd, Description: "end of the root's options: the next argument is the word, even one starting with -"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Word          string   // "" when none was given
	Args          []string // what the component gets after the word
}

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
	var bad error // the first wrong option
	i := 0
	for ; i < len(args) && args[i] != cli.OptEnd && cli.LooksLikeOption(args[i]); i++ {
		name, _, hasValue := strings.Cut(args[i], "=")
		o := Options.Find(name)
		switch {
		case bad != nil && (o == nil || hasValue):
		case o == nil:
			bad = wrong("unknown option %q; the root's options are %s", args[i], strings.Join(Options.Names(), ", "))
		case hasValue:
			bad = wrong("option %s is a switch and takes no value", o.Name)
		default:
			r.Help = r.Help || o.Name == cli.OptHelp
			r.Version = r.Version || o.Name == cli.OptVersion
			moved = append(moved, args[i])
		}
	}
	if i < len(args) && args[i] == cli.OptEnd {
		i++
	}
	switch {
	case i < len(args) && bad == nil:
		return Request{Word: args[i], Args: append(moved, args[i+1:]...)}, nil
	case i == len(args) && r.Help:
		return Request{Help: true}, nil
	case bad != nil:
		return Request{}, bad
	case r.Version:
		return Request{Version: true}, nil
	}
	return Request{}, wrong("no word given: %s <word> [arguments...]", Name)
}

// wrong is the error for a command line the definition alone rejects.
func wrong(format string, args ...any) error {
	return CodeUsage.Fail(map[string]any{"options": Options.Names()}, format, args...)
}
