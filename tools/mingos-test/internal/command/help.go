package command

import (
	"fmt"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

// Argument describes the positional arguments of a command.
type Argument struct {
	Name        string `json:"name"`
	Repeatable  bool   `json:"repeatable"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
}

// CommandDoc describes one command.
type CommandDoc struct {
	Name      string     `json:"name"`
	Usage     string     `json:"usage"`
	Summary   string     `json:"summary"`
	Writes    string     `json:"writes"`
	Arguments []Argument `json:"arguments"`
	Options   []string   `json:"options"`    // names of the options it takes
	ExitCodes []cli.Code `json:"exit_codes"` // what each code of the table means for it
}

// Format is a data format this program owns, with the version it writes.
type Format struct {
	Name        string `json:"name"`
	Version     int    `json:"version"`
	Description string `json:"description"`
}

// HelpDoc is the self-description. The JSON form (stdout not a terminal)
// and the text form (stdout a terminal) are the same document rendered two
// ways.
type HelpDoc struct {
	Type         string       `json:"type"` // "help"
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Summary      string       `json:"summary"`
	Usage        string       `json:"usage"`
	HumanOutput  string       `json:"human_output"`
	MachineOut   string       `json:"machine_output"`
	TierRule     string       `json:"tier_directive"`
	SwitchRule   string       `json:"switch_directive"`
	Commands     []CommandDoc `json:"commands"`
	Options      []Option     `json:"options"`
	ExitCodes    cli.Table    `json:"exit_codes"`
	WrapperCodes []cli.Code   `json:"exec_wrapper_exit_codes"`
	Formats      []Format     `json:"formats"`
	Relation     string       `json:"relation"`
}

const (
	runUsage     = Name + " [" + CommandRun + "] [options] [--] [TestName...]"
	verdictUsage = Name + " " + CommandVerdict + " [options] [--] COMMIT"
)

// Help builds the self-description from the definition above.
// notRecorded are the codes a plain run's run_record.not_recorded carries,
// from the code that sets them.
func Help(notRecorded []string) HelpDoc {
	return HelpDoc{
		Type:    "help",
		Name:    Name,
		Version: Version,
		Summary: "Runs the Go tests of the current module and reports an outcome for every selected test: pass, fail or unprocessed. " +
			"Two commands, picked by the first argument that is not an option: run (also when that argument is no command's word) tests the working tree as it is; verdict judges one committed version. " +
			"A test named like a command word is named after --.",
		Usage: runUsage + "\n" + verdictUsage,
		HumanOutput: "People run it by hand: when stdout is a terminal the same result is rendered for reading " +
			"(progress on stderr, the result on stdout), with the same exit code.",
		MachineOut: "Otherwise JSON Lines on stdout, stderr silent: a \"start\" line (version, run_id), \"progress\" lines, " +
			"and exactly one terminal line last — \"summary\" when tests were selected, \"error\" when the run could not start.",
		TierRule: "A test declares its tier with the line //mingos:tier N (N = 1, 2 or 3) in its doc comment; without one it is tier 1. " +
			"Any other //mingos: line, or a directive not on a test function or given twice, stops the run naming the file and line (error code bad_directive).",
		SwitchRule: "A test that runs only when the caller turns it on declares //mingos:switch NAME (one environment variable name) in its doc comment. " +
			"With NAME unset or empty the switch is off: the test is not selected, not counted, and listed in the summary's switched_off with its variable — " +
			"so a run that exits 0 did not run it; named on the command line it is recorded unprocessed with reason switched_off. " +
			"Give NAME a non-empty value to turn it on; the test process sees the value only if the sealing module's environment whitelist passes NAME. A switch without a name, or with two, stops the run like a bad tier directive.",
		Commands:     []CommandDoc{runDoc(notRecorded), verdictDoc()},
		Options:      Options,
		ExitCodes:    Codes,
		WrapperCodes: WrapperCodes,
		Formats: []Format{
			{Name: record.FormatName, Version: record.FormatVersion,
				Description: "the pass record a verdict leaves below the cache base (mingos/test); described with samples in tools/mingos-test/internal/record (FORMAT.md, samples/)"},
			{Name: record.RunFormatName, Version: record.RunFormatVersion,
				Description: "the run record a plain run leaves below the cache base (mingos/test), beside the pass records; described with samples in tools/mingos-test/internal/record (FORMAT.md, samples/run/)"},
		},
		Relation: "--help prints this document; as JSON when stdout is not a terminal, as text when it is. `" + CommandVerdict + " --help` prints the same document.",
	}
}

func runDoc(notRecorded []string) CommandDoc {
	return CommandDoc{
		Name:  CommandRun,
		Usage: runUsage,
		Summary: "Tests the working tree of the current directory as it is now, tiers 1 and 2 (--full: all three). " +
			"When no test is named and neither --seed nor --timeout is given, it takes the key of the run — the checkout's HEAD tree, " +
			"the module, this program's content, go's settings, the whitelisted variables, the word list given or not and its content, " +
			"the ignored files of the working tree by path and content (a symbolic link, committed or ignored, by the path it holds only, not by what lies there), the repository's own settings (config, config.worktree, info/, hooks/ and the like of its git directories, by path and content; not its history), the tiers and the switches turned on — " +
			"provided the directory lies in a git working tree whose index is HEAD's tree with no entry flagged or unmerged and whose files are exactly HEAD (index flags and status settings do not hide a change; an untracked file that is not ignored counts as one), " +
			"whose own configuration sets nothing that makes git read another file (core.attributesFile, core.excludesFile, core.hooksPath, core.worktree, core.fsmonitor, include.path, includeIf.*.path) " +
			"and go builds nothing from outside it (the module, a replace with a local path, the go.work it uses). " +
			"A run record of that key written less than 7 days ago is recognised: no test starts, exit 0, and the summary reports the recorded run's " +
			"seed (seed_source \"record\"), parallelism, outcomes, platform_excluded, out_of_scope and switched_off; its readings and duration are its own. " +
			"Otherwise it runs, and writes the run record when every selected test passed (at least one; tests behind a switch that is off do not stop it) and the key, taken again after the run, is the one taken before it. " +
			"A run's summary carries \"run_record\": reused, recorded, run_id (when reused: the run_id of the run that wrote the record), record_written, " +
			"rerun_reason (\"\", \"expired\", \"broken\", \"too_new\"), records {path, source} and, when it neither stood on a record nor wrote one, " +
			"not_recorded {code, message} with code one of " + strings.Join(notRecorded, ", ") + ". " +
			"Run records are not pass records: a verdict never stands on one, nor a run on a verdict's, and --full and the default scope do not stand for each other. " +
			"What happens to the record never changes the run's outcome or exit code.",
		Writes: "One run record below the cache base, in mingos/test (the verdict's directory: $" + basedir.VarXDGCacheHome + " when it holds an absolute path, " +
			"else $" + basedir.VarHome + "/.cache; " + basedir.VarLocalAppData + " on Windows), when it records; nothing in the project. " +
			"Its own temporary area under TMPDIR is removed before it exits. " +
			"The go commands it starts run with the caller's environment and write only what go always writes: " +
			"its build cache (GOCACHE when given) and telemetry. Test processes see a sealed home instead of the real one.",
		Arguments: []Argument{{Name: "TestName", Repeatable: true,
			Description: "run exactly the tests with this name, in every package, whatever their tier; a name that matches no test is reported unprocessed"}},
		Options:   optionNames(CommandRun),
		ExitCodes: Codes,
	}
}

func verdictDoc() CommandDoc {
	codes := make([]cli.Code, len(Codes))
	copy(codes, Codes)
	for i, c := range codes {
		if m, ok := VerdictMeanings[c.Code]; ok {
			codes[i].Meaning = m
		}
	}
	return CommandDoc{
		Name:  CommandVerdict,
		Usage: verdictUsage,
		Summary: "Judges one committed version, asked in a clean checkout of it — the working tree's HEAD is the commit and git status shows nothing " +
			"and, when this program's main module is the judged module, every file go built into it from that module is the commit's, byte for byte, " +
			"ignored, untracked or hidden by an index flag as it may be (else error not_at_candidate or dirty_worktree, exit 5): this program, which judges, is built from that checkout. " +
			"Takes the commit's content out of the repository (read only: git archive) into a copy of its own " +
			"with a git repository that leads nowhere back, and runs every test of every tier there; the working tree is not looked at. " +
			"When every test passed it writes a pass record, and a later verdict of the same content under the same settings recognises it " +
			"and starts no test at all; records older than 7 days are not recognised. The private word list must be given in " + testseal.WordsVar +
			": without it a verdict is not a pass. The summary carries a \"verdict\" object: commit, tree, reused, recorded, record_written, attempt, " +
			"rerun_reason (\"\", \"expired\", \"broken\", \"too_new\") and records {path, source}; its commit and fingerprint are the named commit's, " +
			"its module_root the module's directory in the checkout. A reused verdict reports the recorded run's seed (seed_source \"record\"), parallelism, " +
			"outcomes, platform_excluded and fingerprint; only its duration is its own.",
		Writes: "One pass record below the cache base, in mingos/test: the cache base is $" + basedir.VarXDGCacheHome + " when it holds an absolute path, " +
			"else $" + basedir.VarHome + "/.cache (" + basedir.VarLocalAppData + " on Windows); the summary's verdict.records names it and the variable it came from. " +
			"Besides that, what run writes apart from its run record (its own temporary area, removed before it exits, and what go always writes); no run record, and nothing in the repository.",
		Arguments: []Argument{{Name: "COMMIT", Required: true,
			Description: "the commit to judge, any way git names one: a full or short commit id, a branch, a tag (an annotated tag is taken to its commit)"}},
		Options:   optionNames(CommandVerdict),
		ExitCodes: codes,
	}
}

func optionNames(cmd string) []string {
	var names []string
	for _, o := range Options {
		for _, c := range o.Commands {
			if c == cmd {
				names = append(names, o.Name)
			}
		}
	}
	return names
}

// Text renders the help document for a person.
func (h HelpDoc) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n%s\n\nUsage:\n  %s\n\n%s\n%s\n\n%s\n", h.Name, h.Version, h.Summary,
		strings.ReplaceAll(h.Usage, "\n", "\n  "), h.HumanOutput, h.MachineOut, h.TierRule+"\n"+h.SwitchRule)
	for _, c := range h.Commands {
		fmt.Fprintf(&b, "\nCommand %s: %s\n\n%s\n%s\n", c.Name, c.Usage, c.Summary, c.Writes)
		for _, a := range c.Arguments {
			name := a.Name
			if a.Repeatable {
				name += "..."
			}
			fmt.Fprintf(&b, "  %-22s %s\n", name, a.Description)
		}
		fmt.Fprintf(&b, "  options: %s\n", strings.Join(c.Options, ", "))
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
	for _, c := range h.Commands {
		fmt.Fprintf(&b, "\nExit codes of %s:\n", c.Name)
		for _, code := range c.ExitCodes {
			fmt.Fprintf(&b, "  %-4d %-17s %s\n", code.Code, code.Name, code.Meaning)
		}
	}
	b.WriteString("\nExit codes of the -exec wrapper around each test program (seen by go, not by you):\n")
	for _, c := range h.WrapperCodes {
		fmt.Fprintf(&b, "  %-4d %-17s %s\n", c.Code, c.Name, c.Meaning)
	}
	for _, f := range h.Formats {
		fmt.Fprintf(&b, "\nFormat %s, version %d: %s\n", f.Name, f.Version, f.Description)
	}
	return b.String()
}
