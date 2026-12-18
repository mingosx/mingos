package command

import (
	"strconv"
	"strings"

	release "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
)

// The environment variables the tool reads (the entry reads them).
const (
	VarWords        = "MINGOS_FORBIDDEN_WORDS_FILE"
	VarToken        = "GH_TOKEN"
	VarActor        = "GITHUB_TRIGGERING_ACTOR"
	VarRef          = "GITHUB_REF"
	VarSHA          = "GITHUB_SHA"
	VarOutput       = "GITHUB_OUTPUT"
	varOtherToken   = "GITHUB_TOKEN"
	varPromptsOff   = "GH_PROMPT_DISABLED"
	varNoUpdateNote = "GH_NO_UPDATE_NOTIFIER"
)

const failedMark = github.FailedMark

// Variable is one environment variable the tool reads.
type Variable struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

var variables = []Variable{
	{VarWords, "build: the absolute path of the private word list (one word per line, case ignored, # comments, a marker after a word keeping it out of docs/); /dev/stdin reads it from standard input, within 10 seconds; build refuses without it"},
	{VarToken, "guard, draft, publish-draft: the token gh is given, in its environment only — on a hosted runner the run's own (github.token); " + varOtherToken + " and a login gh has stored do not count"},
	{VarActor, "guard, draft, publish-draft: who triggered this attempt of the run (a rerun's own, set by the hosted runner); it must be the machine account " + github.MachineLogin},
	{VarRef, "guard: the run's ref; it must be refs/heads/main"},
	{VarSHA, "guard: the commit the run checks out; the draft stage's commit must be it"},
	{VarOutput, "build and draft: when set (a hosted runner's step), the file they append the step's outputs to — build tag=<tag>, draft draft_id=<id> — once they succeeded; the result is on stdout either way"},
	{basedir.VarHome, "build: the cache base is $HOME/.cache unless " + basedir.VarXDGCacheHome + " holds an absolute path; the fixed release directory lies below it"},
	{basedir.VarXDGCacheHome, "build: when an absolute path, the cache base"},
}

// HelpDoc is the tool's only self-description, generated from the command
// definition; --help anywhere before -- prints this same document.
type HelpDoc struct {
	Program     string         `json:"program"`
	Version     string         `json:"version"`
	Usage       string         `json:"usage"`
	Description string         `json:"description"`
	Relation    string         `json:"relation"`
	Commands    []Command      `json:"commands"`
	Options     []Option       `json:"options"`
	Environment []Variable     `json:"environment"`
	Output      string         `json:"output"`
	ExitCodes   cli.Table      `json:"exit_codes"`
	ErrorCodes  []failure.Info `json:"error_codes"`
	Release     string         `json:"release"`
	Repository  string         `json:"repository"`
	Account     string         `json:"account"`
}

func help(version string) HelpDoc {
	var systems []string
	for _, p := range release.Platforms {
		systems = append(systems, p.GOOS+"/"+p.GOARCH)
	}
	return HelpDoc{
		Program: Name, Version: version, Usage: usage,
		Description: "the release tool of mingos, started as go tool " + Name + " in the module: build puts a commit's release into a release directory, on the development machine (its fixed release directory) and on the release workflow's hosted runner (--out); guard, draft and publish-draft are the steps of that workflow (.github/workflows/release.yml) that talk to GitHub with the run's own token: the gate, the draft he is shown, and its publishing once he said so. It reads the main checkout and never changes it",
		Relation:    "--help, -h and <command> --help all print this document",
		Commands:    Commands, Options: Options, Environment: variables,
		Output:     "one JSON object on stdout, stderr silent; every output carries program and version (--version adds commit and modified). An error: type error, code, message, hint, details",
		ExitCodes:  Codes,
		ErrorCodes: failure.Table,
		Release: "a release holds " + release.FormatName + " (the release format's version, " + strconv.Itoa(release.FormatVersion) + "), " + release.RootName + "_<goos>_<goarch> and " + release.InstallerName + "_<goos>_<goarch> (.exe on Windows) for " +
			strings.Join(systems, ", ") + ", and " + release.SumsName + " naming the others in the format of shasum -a 256 with bare file names; the fixed release directory is <cache base>/" + strings.Join(release.FixedDir(), "/") + "/" +
			"; the installer installs from a release directory: <dir>/" + release.InstallerName + "_<goos>_<goarch> install --from <dir>",
		Repository: github.Repo,
		Account:    github.MachineLogin,
	}
}
