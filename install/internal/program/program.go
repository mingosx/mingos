// Package program is the installer's own error codes, beside those package cli
// has for every program.
package program

import "github.com/mingosx/mingos/shared/cli"

// Codes are all of them.
var Codes cli.Codes

var (
	CodeWithSudo = Codes.Add("with_sudo", "started through sudo with the user's own home (details: home): what it writes there would be root's, and no install or uninstall without sudo could change it again; nothing was written",
		"leave out sudo: run the same command")
	CodeReleaseUnusable = Codes.Add("release_unusable", "the directory --from names (details: source) holds no whole release for this system; nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseWontStart = Codes.Add("release_wont_start", "the release is whole, but its root, run once as a trial (details: path), did not start or did not end well; the same release would bring the same program",
		"nothing was installed; if the system blocked it, a security setting has to allow it first")
	CodeTargetNotOurs = Codes.Add("target_not_ours", "what is in the place of the command mingos is not mingos (details: path and kind) and was left as it is: an install wrote nothing, an uninstall removed all the rest of mingos",
		"move that away, or remove it if it is not needed (mingos neither replaces nor removes what it does not know), then run the same command")
	CodeBusy = Codes.Add("busy", "another install or uninstall is at work in this home; nothing was written",
		"once the other install or uninstall has ended, run the same command again")
	CodeSelfUninstall = Codes.Add("self_uninstall", "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"run "+cli.UninstallLine)
	CodeNotRemoved = Codes.Add("not_removed", "an uninstall could not remove the files details.files names, each with its path and what the system said (error); it removed all the rest of mingos. On Windows, .mingos.exe.replaced.<number> and .mingos-install.exe.replaced.<number> are older mingos programs, which an update moved aside: one that stays is mostly a mingos still open",
		"if one of them is in use, first close the program that uses it; else fix what its error says; then run "+cli.UninstallLine)
)
