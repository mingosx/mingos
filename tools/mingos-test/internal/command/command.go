// Package command is mingos-test's command definition: its version, its
// options and arguments, its exit-code table and its tier time limits. The
// parser, the help document and the usage errors are all derived from it.
package command

import (
	"fmt"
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
)

// Codes is the exit-code table.
var Codes = cli.Table{
	{Code: cli.ExitOK, Name: "ok", Meaning: "every selected test passed"},
	{Code: cli.ExitAttention, Name: "attention", Meaning: "some test failed, or only part of the selected tests got processed"},
	{Code: cli.ExitUsage, Name: "usage", Meaning: "the command line is wrong; see --help"},
	{Code: ExitNoneProcessed, Name: "none_processed", Meaning: "tests were selected (or named) but none of them got processed; the summary says why for each"},
	{Code: ExitNothingSelected, Name: "nothing_selected", Meaning: "the default scope holds no test in this module"},
	{Code: ExitCannotRun, Name: "cannot_run", Meaning: "the project or the environment stops the run before any test starts; the error object says what"},
	{Code: ExitInternal, Name: "internal", Meaning: "a bug in mingos-test"},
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
	Name        string `json:"name"`
	Short       string `json:"short,omitempty"`
	Value       string `json:"value,omitempty"` // placeholder; empty for a switch
	Type        string `json:"type"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

// Options lists every option. Switches take no value (there is no way to
// turn one off: leave it out).
var Options = []Option{
	{Name: "--full", Type: "bool", Description: "run every tier, tier 3 included; without it only tiers 1 and 2 run (tests named on the command line run whatever their tier)"},
	{Name: "--seed", Value: "N", Type: "integer", Default: "random", Description: "seed for the shuffled test order; give a run's reported seed to replay its order"},
	{Name: "--timeout", Value: "DURATION", Type: "duration", Default: "per tier: 10s, 2m, 10m for each selected test of tier 1, 2, 3, summed per package", Description: "time limit for each test package (Go duration such as 90s or 5m); at the limit the package's whole process group is killed and its running test fails with reason \"timeout\""},
	{Name: "--help", Short: "-h", Type: "bool", Description: "print this description and exit 0; JSON when stdout is not a terminal"},
	{Name: "--version", Type: "bool", Description: "print the program version and exit 0"},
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
}

// UsageError is a command line that the definition alone rejects.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Parse reads the arguments after the program name. --help/-h and then
// --version win over everything else on the line (outside option values
// and after "--"); otherwise every option is checked.
func Parse(args []string) (Request, error) {
	switch {
	case present(args, "--help", "-h"):
		return Request{Help: true}, nil
	case present(args, "--version"):
		return Request{Version: true}, nil
	}
	var r Request
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			r.addNames(args[i+1:])
			break
		}
		if !looksLikeOption(a) {
			r.addNames([]string{a})
			continue
		}
		name, val, hasVal := strings.Cut(a, "=")
		o := lookup(name)
		if o == nil {
			return Request{}, &UsageError{fmt.Sprintf("unknown option %s; the options are %s", name, optionList())}
		}
		if seen[o.Name] {
			return Request{}, &UsageError{fmt.Sprintf("option %s given twice", o.Name)}
		}
		seen[o.Name] = true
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
	return r, nil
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
