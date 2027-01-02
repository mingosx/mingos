// Package codes is the installer's own error codes, beside those package cli
// has for every program. They are here and not in package command, where a
// component's own belong, because the packages below that one report them too.
package codes

import "github.com/mingosx/mingos/shared/cli"

var All cli.Codes

// freeFiles is how the way out of not_removed begins, whatever was to go.
const freeFiles = "if one of them is in use, first close the program that uses it; else fix what its error says; then "

// AgainHint replaces not_removed's hint when only components were to go: the
// line that removes all of mingos must not be said then.
const AgainHint = freeFiles + "run the same command again"

var (
	WithSudo = All.Add("with_sudo", "started through sudo with the user's own home (details: home): what it writes there would be root's, and no install or uninstall without sudo could change it again; nothing was written",
		"leave out sudo: run the same command")
	ReleaseUnusable = All.Add("release_unusable", "the directory --from names (details: source) holds no whole release for this system; nothing was written",
		"run "+cli.InstallLine)
	ReleaseWontStart = All.Add("release_wont_start", "the release is whole, but one of its programs, run once as a trial (details: path), did not start or did not end well; the same release would bring the same program",
		"nothing was installed; if the system blocked it, a security setting has to allow it first")
	TargetNotOurs = All.Add("target_not_ours", "what is in the place of the command mingos is not mingos (details: path, of an uninstall also what stays of mingos: kept_dirs and path_hint) and was left as it is: an install wrote nothing, an uninstall of all of mingos removed the rest of it",
		"move what is in the command's place away, or remove it if it is not needed (mingos neither replaces nor removes what it does not know), then run the same command")
	Busy = All.Add("busy", "another install or uninstall is at work in this home; nothing was written",
		"once the other install or uninstall has ended, run the same command again")
	SelfUninstall = All.Add("self_uninstall", "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"run "+cli.UninstallLine)
	NotRemoved = All.Add("not_removed", "an uninstall could not remove the files details.files names, each with its path and what the system said (error); it removed the others it was to remove. On Windows, .mingos.exe.replaced.<number> and .mingos-<component>.exe.replaced.<number> are older mingos programs, which an update moved aside: one that stays is mostly a mingos still open",
		freeFiles+"run "+cli.UninstallLine)
)
