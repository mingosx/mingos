// Package program is what the installer, mingos-install, says about itself
// everywhere in it: its name and its error codes.
package program

import (
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// Name is the installer's program name: the "program" of every output and
// the start of its file name in a release directory.
const Name = "mingos-install"

// SameCommand is, in a hint, the command the caller typed.
const SameCommand = "the same command"

// MoveAway is, in a hint, what to do about a stranger in the command's place.
const MoveAway = "move that away, or remove it if it is not needed (mingos neither replaces nor removes what it does not know)"

// Codes are the installer's error codes, beside cli.Internal: split by what
// the caller does next.
var Codes cli.Codes

var (
	CodeUsage = Codes.Add("usage", "the command line is wrong (exit 2)",
		"--help lists the words and their options")
	CodeBaseDirUnknown = Codes.Add("base_dir_unknown", "a base directory cannot be found: "+basedir.VarHome+" (on Windows "+basedir.VarUserProfile+" or "+basedir.VarLocalAppData+") is unset or not an absolute path; nothing was written",
		"set "+basedir.VarHome+" (on Windows "+basedir.VarUserProfile+" and "+basedir.VarLocalAppData+") to an absolute path, then run "+SameCommand)
	CodeWithSudo = Codes.Add("with_sudo", "started through sudo with the user's own home (details: home): what it writes there would be root's, and no install or uninstall without sudo could change it again; nothing was written",
		"leave out sudo: run "+SameCommand)
	CodeNoSource = Codes.Add("no_source", "no release directory to install from: what --from names is not a directory, or is relative and the working directory cannot be read; nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseTooNew = Codes.Add("release_too_new", "the release's FORMAT names a release format newer than this installer reads (details: format, the release's lowest reader version, and supported, this installer's); nothing else of the release was read, nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseDamaged = Codes.Add("release_damaged", "SHA256SUMS does not vouch for FORMAT or a program of this platform: a byte changed, its line missing, the file cut short, FORMAT missing or not one number, or SHA256SUMS itself missing or unreadable as shasum -a 256 output; nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseUnexpected = Codes.Add("release_unexpected", "a program's build information is not what is expected — another main package, another platform, no commit, built from a modified tree, the programs from different commits — or the release lacks a program for this platform; nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseWontStart = Codes.Add("release_wont_start", "the release's root does not start: run where it lies with --version, it does not end by itself with 0 within the limit (details: path); nothing was installed",
		"run "+cli.InstallLine)
	CodeTargetNotOurs = Codes.Add("target_not_ours", "what is in the place of the command mingos is not mingos (details: path and kind) and was left as it is: an install wrote nothing but the lock, an uninstall removed all the rest of mingos",
		MoveAway+", then run "+SameCommand)
	CodeBusy = Codes.Add("busy", "another install or uninstall holds the lock and did not end within the wait (details: lock and wait); nothing was written",
		"wait until the other install or uninstall has ended, then run "+SameCommand)
	CodeSelfUninstall = Codes.Add("self_uninstall", "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"run "+cli.UninstallLine)
	CodeNotRemoved = Codes.Add("not_removed", "an uninstall could not remove the files details.files names, each with its path and what the system said (error); it removed all the rest of mingos. On Windows, .mingos.exe.replaced.<number> and .mingos-install.exe.replaced.<number> are older mingos programs, which an update moved aside: one that stays is mostly a mingos still open. If what is in the place of the command is not mingos either, details.command has its path and kind",
		"if one of them is in use, first close the program that uses it; else fix what its error says; then run "+cli.UninstallLine)
	CodeIOFailed = Codes.Add("io_failed", "reading or writing the file system failed (details: path, error); an install or uninstall that fails half way stops there and takes nothing back: the next run finishes it",
		"fix what the system said about that path, then run "+SameCommand)
)

// IOFailed is the error for a file system operation op on path.
func IOFailed(op, path string, err error) *cli.Error {
	return CodeIOFailed.Fail(map[string]string{"op": op, "path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}
