package command

import (
	format "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/shared/cli"
)

// HelpDoc is the installer's only self-description, generated from the
// command definition; --help before or after a word prints this same
// document.
type HelpDoc struct {
	program.Identity
	Usage        string             `json:"usage"`
	Description  string             `json:"description"`
	Relation     string             `json:"relation"`
	Words        []Word             `json:"words"`
	Options      []Option           `json:"options"`
	Output       string             `json:"output"`
	ExitCodes    cli.Table          `json:"exit_codes"`
	ErrorCodes   []program.CodeInfo `json:"error_codes"`
	Formats      []formatOut        `json:"formats"`
	Release      string             `json:"release"`
	Limits       limitsOut          `json:"limits"`
	Places       placesOut          `json:"places"`
	FirstInstall string             `json:"first_install"` // the line that installs or updates mingos on this system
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

// placesOut is where this installer puts things in this environment;
// Error is set when a base directory cannot be found.
type placesOut struct {
	Root      string       `json:"root,omitempty"`
	Installer string       `json:"installer,omitempty"`
	Manifest  string       `json:"manifest,omitempty"`
	Receipt   string       `json:"receipt,omitempty"`
	Lock      string       `json:"lock,omitempty"`
	Bases     layout.Bases `json:"bases"`
	Error     string       `json:"error,omitempty"`
}

func help(in Input) HelpDoc {
	h := HelpDoc{
		Identity:    in.Identity,
		Usage:       program.Name + " [--help | --version] | " + program.Name + " install --from DIR [--dry-run] | " + program.Name + " uninstall",
		Description: "the installer, a component of mingos: puts the root mingos where PATH finds it and itself beside it off PATH, registers install and uninstall with the root (mingos install, mingos uninstall), and takes them away again; in the home it touches no file it did not put there and changes no shell start-up file",
		Relation:    "--help, -h, install --help and uninstall --help all print this document",
		Words:       Words,
		Options:     Options,
		Output:      "one JSON object on stdout, stderr silent; every output carries program, version, commit and modified. install: outcome (installed | already_installed), dry_run, source {path, from: option}, installed_commit, writes, on_path, path_hint, shadowed_by, still_running_old, places. uninstall: outcome (uninstalled | already_uninstalled), removed, kept, kept_dirs. An error: type error, code, message, hint, details",
		ExitCodes:   Codes,
		ErrorCodes:  program.CodeTable(),
		Formats: []formatOut{
			{Name: "release", Version: format.FormatVersion,
				Description: "the release directory it installs from: it reads " + format.FormatName + " first — one number, the lowest reader version; a release whose number is higher than this version is refused (release_too_new), one without it is damaged — then " + release.SumsName + ", which must vouch for " + format.FormatName + " and this system's two programs (install/contract); before it installs, it runs the root there with --version, first making it executable when it is not, and changes nothing else there"},
			{Name: "receipt", Version: receipt.FormatVersion,
				Description: "the install record (places.receipt): commit, files {role, path, sha256}, dirs it made, the install in flight (pending), and source, empty since 0.2.0; read and written by this installer only"}},
		Release:      "a release directory holds " + format.FormatName + ", the programs mingos_<goos>_<goarch> and " + program.Name + "_<goos>_<goarch> (.exe on Windows), built with -buildvcs=true from one clean commit, and " + release.SumsName + " in the format of shasum -a 256",
		Limits:       limitsOut{LockWait: install.LockWait.String(), VersionLimit: versionLimit.String()},
		FirstInstall: program.InstallLine,
	}
	p, err := layout.Resolve(in.Base)
	if err != nil {
		h.Places = placesOut{Error: err.Error()}
		return h
	}
	h.Places = placesOut{Root: p.Root, Installer: p.Installer, Manifest: p.Manifest, Receipt: p.Receipt, Lock: p.Lock, Bases: p.Bases}
	return h
}
