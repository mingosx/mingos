// Package command is mingos-test's command definition: its version, its
// options and arguments, its exit-code table and its tier time limits. The
// parser, the help document and the usage errors are all derived from it.
package command

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
)

// Name is the command's name.
const Name = "mingos-test"

// Version is the program version, carried by every machine output.
const Version = "0.1.0"

// Exit codes of mingos-test beyond the shared 0, 1 and 2.
const (
	ExitNoneProcessed   = 3 // tests were selected, none of them got processed
	ExitNothingSelected = 4 // the default scope holds no test at all
	ExitCannotRun       = 5 // the project or the environment stops the run before it starts
	ExitInternal        = 6 // a bug in mingos-test
	ExitOutputFailed    = 7 // stdout did not take the output
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "every selected test passed"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "some test failed, or only part of the selected tests got processed"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong; see --help"},
	{Code: ExitNoneProcessed, Name: "none_processed", Meaning: "tests were selected (or named) but none of them got processed; the summary says why for each"},
	{Code: ExitNothingSelected, Name: "nothing_selected", Meaning: "the scope holds no test in this module"},
	{Code: ExitCannotRun, Name: "cannot_run", Meaning: "the project or the environment stops the run before any test starts; the error object says what"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in mingos-test"},
	{Code: ExitOutputFailed, Name: "output_failed", Meaning: "stdout refused the output — a write failed, not a reader gone away: what the run or verdict did is not reported, whatever it was"},
}

// The commands, by the word that picks each. Run is also what the program
// does when the first argument is not a command's word.
const (
	CommandRun     = "run"
	CommandVerdict = "verdict"
)

// VerdictMeanings is what each exit code means for a verdict, where it says
// more than the table.
var VerdictMeanings = map[int]string{
	cli.ExitOK:          "the commit passed: every test of every tier passed, now (and the pass is recorded) or in the recorded run recognised",
	cli.ExitAttention:   "not a pass: a test failed, or only part of the tests got processed, or tests behind a switch were off, or the pass record could not be written",
	ExitNothingSelected: "the commit holds no test at all: not a pass",
	ExitCannotRun:       "nothing was judged: no word list, a commit git does not know, not inside a git repository, no cache base, a records file that cannot be read, or the copy could not be made; the error object says what",
}

// Exit codes of the -exec layer that wraps each test program. Go reads
// them, not the caller of mingos-test; the wrapper otherwise passes the test
// program's own ending through unchanged.
const (
	WrapTimeLimit = 124 // the package hit its time limit; its process group was killed
	WrapFailed    = 125 // the wrapper itself failed before starting the test program
)

// WrapperCodes is the -exec layer's code table.
var WrapperCodes = []cli.Code{
	{Code: WrapTimeLimit, Name: "time_limit", Meaning: "the test program hit its package time limit; its whole process group was killed (stderr and the run's records say so)"},
	{Code: WrapFailed, Name: "wrapper_failed", Meaning: "the wrapper could not start the test program; stderr says why"},
}

// TierLimits is the time each test of a tier may take. A package's limit
// is the sum over its selected tests, unless --timeout gives one.
var TierLimits = map[int]time.Duration{
	1: 10 * time.Second,
	2: 2 * time.Minute,
	3: 10 * time.Minute,
}

// Tiers are the tier values a test may declare; the default scope runs
// DefaultTiers, --full runs all of them.
var (
	Tiers        = []int{1, 2, 3}
	DefaultTiers = []int{1, 2}
)

// Option is one option of the command line.
type Option struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Value       string   `json:"value,omitempty"` // placeholder; empty for a switch
	Type        string   `json:"type"`
	Default     string   `json:"default,omitempty"`
	Description string   `json:"description"`
	Commands    []string `json:"commands"` // the commands that take it
}

// Commands lists every command's word.
var Commands = []string{CommandRun, CommandVerdict}

var both = Commands

// Options lists every option. Switches take no value (there is no way to
// turn one off: leave it out).
var Options = []Option{
	{Name: "--full", Type: "bool", Commands: []string{CommandRun}, Description: "run every tier, tier 3 included; without it only tiers 1 and 2 run (tests named on the command line run whatever their tier); its run record is its own, a default run's does not stand for it nor it for a default run; a verdict always runs every tier and takes no --full"},
	{Name: "--seed", Value: "N", Type: "integer", Default: "random", Commands: both, Description: "seed for the shuffled test order; give a run's reported seed to replay its order (the tests then run one at a time); a run given it neither stands on a run record nor writes one"},
	{Name: "--timeout", Value: "DURATION", Type: "duration", Default: "per tier: 10s, 2m, 10m for each selected test of tier 1, 2, 3, summed per package", Commands: []string{CommandRun}, Description: "time limit for each test package (Go duration such as 90s or 5m); at the limit the package's whole process group is killed and its running test fails with reason \"timeout\"; a verdict always keeps the tier limits, which are part of what its pass record stands for, and takes no --timeout; a run given it neither stands on a run record nor writes one"},
	{Name: "--help", Short: "-h", Type: "bool", Commands: both, Description: "print this description and exit 0; JSON when stdout is not a terminal"},
	{Name: "--version", Type: "bool", Commands: both, Description: "print the program version and exit 0"},
}

// Request is a parsed command line.
type Request struct {
	Help, Version bool
	Full          bool
	Seed          int64
	SeedGiven     bool
	Timeout       time.Duration
	TimeoutGiven  bool
	Names         []string // tests named on the command line, in order, once each
	// Command is the command picked: CommandRun or CommandVerdict. Commit
	// is the commit a verdict names, as the caller wrote it.
	Command string
	Commit  string
}

// UsageError is a command line that the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Parse reads the arguments after the program name. --help/-h and then
// --version win over everything else on the line (outside option values
// and after "--"); otherwise every option is checked. The first argument
// that is not an option, when it comes before "--" and is a command's
// word, picks that command, wherever the options stand (without one the
// command is run); every other argument is the command's.
func Parse(args []string) (Request, error) {
	switch {
	case present(args, "--help", "-h"):
		return Request{Help: true}, nil
	case present(args, "--version"):
		return Request{Version: true}, nil
	}
	r := Request{Command: CommandRun}
	var given []*Option
	var positional []string
	wordAllowed := true // the next positional may still be a command's word
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !looksLikeOption(a) {
			if wordAllowed && slices.Contains(Commands, a) {
				r.Command = a
			} else {
				positional = append(positional, a)
			}
			wordAllowed = false
			continue
		}
		name, val, hasVal := strings.Cut(a, "=")
		o := lookup(name)
		if o == nil {
			return Request{}, &UsageError{fmt.Sprintf("unknown option %s; the options are %s", name, optionList())}
		}
		if slices.Contains(given, o) {
			return Request{}, &UsageError{fmt.Sprintf("option %s given twice", o.Name)}
		}
		given = append(given, o)
		switch {
		case o.Value == "" && hasVal:
			return Request{}, &UsageError{fmt.Sprintf("option %s is a switch and takes no value", o.Name)}
		case o.Value != "" && !hasVal && i+1 == len(args):
			return Request{}, &UsageError{fmt.Sprintf("option %s needs a value %s", o.Name, o.Value)}
		case o.Value != "" && !hasVal:
			i++
			val = args[i]
		}
		if err := r.set(o.Name, val); err != nil {
			return Request{}, &UsageError{fmt.Sprintf("option %s: %v", o.Name, err)}
		}
	}
	cmd := r.Command
	for _, o := range given {
		if !slices.Contains(o.Commands, cmd) {
			return Request{}, &UsageError{fmt.Sprintf("option %s is not an option of %s; %s takes %s", o.Name, cmd, cmd, optionsOf(cmd))}
		}
	}
	if cmd == CommandRun {
		r.addNames(positional)
		return r, nil
	}
	switch {
	case len(positional) == 0:
		return Request{}, &UsageError{"verdict needs the commit to judge: a commit id, a branch or a tag"}
	case len(positional) > 1:
		return Request{}, &UsageError{fmt.Sprintf("verdict takes exactly one commit, got %d arguments (%s); it runs every test, so it takes no test names",
			len(positional), strings.Join(positional, " "))}
	}
	r.Commit = positional[0]
	return r, nil
}

// optionsOf lists the options a command takes.
func optionsOf(cmd string) string {
	var names []string
	for _, o := range Options {
		if slices.Contains(o.Commands, cmd) {
			names = append(names, o.Name)
		}
	}
	return strings.Join(names, ", ")
}

func (r *Request) set(name, val string) error {
	switch name {
	case "--full":
		r.Full = true
	case "--seed":
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return fmt.Errorf("%q is not an integer", val)
		}
		r.Seed, r.SeedGiven = n, true
	case "--timeout":
		d, err := time.ParseDuration(val)
		if err != nil || d <= 0 {
			return fmt.Errorf("%q is not a positive duration such as 90s or 5m", val)
		}
		r.Timeout, r.TimeoutGiven = d, true
	default:
		// --help and --version never get here: Parse answers them first.
		panic("command: option without a handler: " + name)
	}
	return nil
}

// addNames adds test names; naming a test twice names it once.
func (r *Request) addNames(names []string) {
	for _, n := range names {
		dup := false
		for _, m := range r.Names {
			dup = dup || m == n
		}
		if !dup {
			r.Names = append(r.Names, n)
		}
	}
}

// present reports whether one of the words appears as an option of its
// own: before "--" and not in the value position of a value option.
func present(args []string, words ...string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return false
		}
		for _, w := range words {
			if a == w {
				return true
			}
		}
		if o := lookup(a); o != nil && o.Value != "" {
			i++ // a's value follows
		}
	}
	return false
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

func optionList() string {
	var parts []string
	for _, o := range Options {
		s := o.Name
		if o.Short != "" {
			s += " (" + o.Short + ")"
		}
		if o.Value != "" {
			s += " " + o.Value
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// Invocation is how a person starts the command inside a module that
// registers it as a tool; hints are written with it.
const Invocation = "go tool " + Name

// HelpHint is the command that shows the full description.
const HelpHint = Invocation + " --help"

// Rerun is the command line, as a POSIX shell takes it, that starts the
// command again with args.
func Rerun(args []string) string {
	line := Invocation
	for _, a := range args {
		line += " " + shellQuote(a)
	}
	return line
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./=:,+@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
