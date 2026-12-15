package command

import (
	"fmt"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
)

// Argument describes the positional arguments.
type Argument struct {
	Name        string `json:"name"`
	Repeatable  bool   `json:"repeatable"`
	Description string `json:"description"`
}

// HelpDoc is the self-description. The JSON form (stdout not a terminal)
// and the text form (stdout a terminal) are the same document rendered two
// ways.
type HelpDoc struct {
	Type         string     `json:"type"` // "help"
	Name         string     `json:"name"`
	Version      string     `json:"version"`
	Summary      string     `json:"summary"`
	Usage        string     `json:"usage"`
	HumanOutput  string     `json:"human_output"`
	MachineOut   string     `json:"machine_output"`
	Writes       string     `json:"writes"`
	TierRule     string     `json:"tier_directive"`
	SwitchRule   string     `json:"switch_directive"`
	Arguments    []Argument `json:"arguments"`
	Options      []Option   `json:"options"`
	ExitCodes    cli.Table  `json:"exit_codes"`
	WrapperCodes []cli.Code `json:"exec_wrapper_exit_codes"`
	Relation     string     `json:"relation"`
}

// Help builds the self-description from the definition above.
func Help() HelpDoc {
	return HelpDoc{
		Type:    "help",
		Name:    Name,
		Version: Version,
		Summary: "Runs the Go tests of the current module and reports an outcome for every selected test: pass, fail or unprocessed.",
		Usage:   Name + " [options] [--] [TestName...]",
		HumanOutput: "People run it by hand: when stdout is a terminal the same result is rendered for reading " +
			"(progress on stderr, the result on stdout), with the same exit code.",
		MachineOut: "Otherwise JSON Lines on stdout, stderr silent: a \"start\" line (version, run_id), \"progress\" lines, " +
			"and exactly one terminal line last — \"summary\" when tests were selected, \"error\" when the run could not start.",
		Writes: "Nothing in the project; its own temporary area under TMPDIR is removed before it exits. " +
			"The go commands it starts run with the caller's environment and write only what go always writes: " +
			"its build cache (GOCACHE when given) and telemetry. Test processes see a sealed home instead of the real one.",
		TierRule: "A test declares its tier with the line //mingos:tier N (N = 1, 2 or 3) in its doc comment; without one it is tier 1. " +
			"Any other //mingos: line, or a directive not on a test function or given twice, stops the run naming the file and line (error code bad_directive).",
		SwitchRule: "A test that runs only when the caller turns it on declares //mingos:switch NAME (one environment variable name) in its doc comment. " +
			"With NAME unset or empty the switch is off: the test is not selected, not counted, and listed in the summary's switched_off with its variable — " +
			"so a run that exits 0 did not run it; named on the command line it is recorded unprocessed with reason switched_off. " +
			"Give NAME a non-empty value to turn it on; the test process sees the value only if the sealing module's environment whitelist passes NAME. A switch without a name, or with two, stops the run like a bad tier directive.",
		Arguments: []Argument{{Name: "TestName", Repeatable: true,
			Description: "run exactly the tests with this name, in every package, whatever their tier; a name that matches no test is reported unprocessed"}},
		Options:      Options,
		ExitCodes:    Codes,
		WrapperCodes: WrapperCodes,
		Relation:     "--help prints this document; as JSON when stdout is not a terminal, as text when it is.",
	}
}

// Text renders the help document for a person.
func (h HelpDoc) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n%s\n\nUsage: %s\n\n%s\n%s\n%s\n\n%s\n\nArguments:\n", h.Name, h.Version, h.Summary, h.Usage,
		h.HumanOutput, h.MachineOut, h.Writes, h.TierRule+"\n"+h.SwitchRule)
	for _, a := range h.Arguments {
		fmt.Fprintf(&b, "  %-22s %s\n", a.Name+"...", a.Description)
	}
	b.WriteString("\nOptions:\n")
	for _, o := range h.Options {
		name := o.Name
		if o.Short != "" {
			name = o.Short + ", " + name
		}
		if o.Value != "" {
			name += " " + o.Value
		}
		fmt.Fprintf(&b, "  %-22s %s", name, o.Description)
		if o.Default != "" {
			fmt.Fprintf(&b, " (default: %s)", o.Default)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nExit codes:\n")
	for _, c := range h.ExitCodes {
		fmt.Fprintf(&b, "  %-4d %-17s %s\n", c.Code, c.Name, c.Meaning)
	}
	b.WriteString("\nExit codes of the -exec wrapper around each test program (seen by go, not by you):\n")
	for _, c := range h.WrapperCodes {
		fmt.Fprintf(&b, "  %-4d %-17s %s\n", c.Code, c.Name, c.Meaning)
	}
	return b.String()
}
