package command

import (
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// HelpDoc is the installer's only self-description, generated from the
// command definition; --help before or after a word prints this same
// document.
type HelpDoc struct {
	cli.Identity
	Usage        string         `json:"usage"`
	Description  string         `json:"description"`
	Relation     string         `json:"relation"`
	Words        []Word         `json:"words"`
	Options      cli.Options    `json:"options"`
	Output       string         `json:"output"`
	ExitCodes    []cli.Exit     `json:"exit_codes"`
	ErrorCodes   []cli.Code     `json:"error_codes"`
	Formats      []formatOut    `json:"formats"`
	Release      string         `json:"release"`
	Limits       limitsOut      `json:"limits"`
	Places       *layout.Places `json:"places"`                 // null when a base directory cannot be found
	PlacesError  string         `json:"places_error,omitempty"` // why
	FirstInstall string         `json:"first_install"`          // the line that installs or updates mingos on this system
}

type formatOut struct {
	Name        string `json:"name"`
	Version     int    `json:"version"`
	Description string `json:"description"`
}

type limitsOut struct {
	LockWait     string `json:"lock_wait"`
	VersionLimit string `json:"version_limit"`
}

func help(id cli.Identity, base basedir.Env) HelpDoc {
	h := HelpDoc{
		Identity:    id,
		Usage:       program.Name + " [--help | --version] | " + program.Name + " install --from DIR | " + program.Name + " uninstall",
		Description: "the installer, a component of mingos: puts the root mingos where PATH finds it and itself beside it off PATH, registers install and uninstall with the root (mingos install, mingos uninstall), and takes them away again; in the home it touches no file it did not put there and changes no shell start-up file",
		Relation:    "--help, -h, install --help and uninstall --help all print this document",
		Words:       Words,
		Options:     Options,
		Output:      "one JSON object on stdout, stderr silent; every output carries program, version, commit and modified. install: outcome (installed | already_installed), installed_commit, on_path, path_hint, shadowed_by, places. uninstall: outcome (uninstalled | already_uninstalled), removed, kept, kept_dirs. An error: type error, code, message, hint, details",
		ExitCodes:   cli.Exits,
		ErrorCodes:  append(program.Codes, cli.Internal),
		Formats: []formatOut{
			{Name: "release", Version: release.FormatVersion,
				Description: "the release directory it installs from: it reads " + release.FormatName + " first — one number, the lowest reader version; a release whose number is higher than this version is refused (release_too_new), one without it is damaged — then " + release.SumsName + ", which must vouch for " + release.FormatName + " and this system's build of each program; before it installs, it runs the root there with --version, first making it executable when it is not, and changes nothing else there"},
			{Name: "receipt", Version: receipt.FormatVersion,
				Description: "the install record (places.receipt): commit, files {path, sha256}, dirs it made, and the install in flight (pending); read and written by this installer only"}},
		Release:      "a release directory holds " + release.FormatName + ", each program (places lists them) as <name>_<goos>_<goarch> (.exe on Windows), built with -buildvcs=true from one clean commit, and " + release.SumsName + " in the format of shasum -a 256",
		Limits:       limitsOut{LockWait: install.LockWait.String(), VersionLimit: versionLimit.String()},
		FirstInstall: program.InstallLine,
	}
	p, err := layout.Resolve(base)
	if err != nil {
		h.PlacesError = err.Error()
		return h
	}
	h.Places = &p
	return h
}
