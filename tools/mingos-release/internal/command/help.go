package command

import (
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
	varOtherToken   = "GITHUB_TOKEN"
	varPromptsOff   = "GH_PROMPT_DISABLED"
	varNoUpdateNote = "GH_NO_UPDATE_NOTIFIER"
)

// Variable is one environment variable the tool reads.
type Variable struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

var variables = []Variable{
	{VarWords, "the absolute path of the private word list (one word per line, case ignored, # comments, \" !docs\" after a word); build and publish refuse without it"},
	{VarToken, "publish: the token of the machine account " + github.MachineLogin + "; only gh is given it, in its environment; " + varOtherToken + " and a login gh has stored do not count"},
	{basedir.VarHome, "the cache base is $HOME/.cache unless " + basedir.VarXDGCacheHome + " holds an absolute path; the fixed release directory lies below it"},
	{basedir.VarXDGCacheHome, "when an absolute path, the cache base"},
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
		Description: "the release tool of mingos, started as go tool " + Name + " in the module: builds a commit's release into the development machine's fixed release directory, and publishes main's head on GitHub's release page; it reads the main checkout and never changes it",
		Relation:    "--help, -h, build --help and publish --help all print this document",
		Commands:    Commands, Options: Options, Environment: variables,
		Output:     "one JSON object on stdout, stderr silent; every output carries program and version (--version adds commit and modified). An error: type error, code, message, hint, details",
		ExitCodes:  Codes,
		ErrorCodes: failure.Table,
		Release: "a release holds " + release.RootName + "_<goos>_<goarch> and " + release.InstallerName + "_<goos>_<goarch> (.exe on Windows) for " +
			strings.Join(systems, ", ") + ", and " + release.SumsName + " in the format of shasum -a 256 with bare file names; the fixed release directory is <cache base>/" + strings.Join(release.FixedDir(), "/") + "/" +
			"; the installer installs from it: <dir>/" + release.InstallerName + "_<goos>_<goarch> install --from <dir>",
		Repository: github.Repo,
		Account:    github.MachineLogin,
	}
}
