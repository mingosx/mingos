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

// Codes are the installer's error codes, beside cli.Internal.
var Codes cli.Codes

var (
	CodeUsage = Codes.Add("usage", "the command line is wrong (exit 2)",
		"--help lists the words and their options")
	CodeBaseDirUnknown = Codes.Add("base_dir_unknown", "a base directory cannot be found: "+basedir.VarHome+" (on Windows "+basedir.VarUserProfile+" or "+basedir.VarLocalAppData+") is unset or not an absolute path; nothing was written",
		"set "+basedir.VarHome+" (on Windows "+basedir.VarUserProfile+" and "+basedir.VarLocalAppData+") to an absolute path, then run the same command")
	CodeWithSudo = Codes.Add("with_sudo", "started through sudo with the user's own home (details: home): what it writes there would be root's, and no install or uninstall without sudo could change it again; nothing was written",
		"leave out sudo: run the same command")
	CodeReleaseUnusable = Codes.Add("release_unusable", "the directory --from names (details: source) holds no whole release for this system; nothing was written",
		"run "+cli.InstallLine)
	CodeReleaseWontStart = Codes.Add("release_wont_start", "the release is whole, but its root, run once as a trial (details: path), did not start or did not end well; the same release would bring the same program; nothing was installed",
		"the system does not let this program run")
	CodeTargetNotOurs = Codes.Add("target_not_ours", "what is in the place of the command mingos is not mingos (details: path and kind) and was left as it is: an install wrote nothing but the lock, an uninstall removed all the rest of mingos",
		"move that away, or remove it if it is not needed (mingos neither replaces nor removes what it does not know), then run the same command")
	CodeBusy = Codes.Add("busy", "another install or uninstall holds the lock and did not end within the wait (details: lock and wait); nothing was written",
		"wait until the other install or uninstall has ended, then run the same command")
	CodeSelfUninstall = Codes.Add("self_uninstall", "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"run "+cli.UninstallLine)
	CodeNotRemoved = Codes.Add("not_removed", "an uninstall could not remove the files details.files names, each with its path and what the system said (error); it removed all the rest of mingos. On Windows, .mingos.exe.replaced.<number> and .mingos-install.exe.replaced.<number> are older mingos programs, which an update moved aside: one that stays is mostly a mingos still open",
		"if one of them is in use, first close the program that uses it; else fix what its error says; then run "+cli.UninstallLine)
	CodeIOFailed = Codes.Add("io_failed", "reading or writing the file system failed (details: path, error); an install or uninstall that fails half way stops there and takes nothing back: the next run finishes it",
		"fix what the system said about that path, then run the same command")
)

// IOFailed is the error for a file system operation op on path.
func IOFailed(op, path string, err error) *cli.Error {
	return CodeIOFailed.Fail(map[string]string{"op": op, "path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}
