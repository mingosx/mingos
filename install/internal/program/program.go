// Package program is what the installer, mingos-install, says about itself
// everywhere in it: its name, its error codes and README's lines.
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

// Codes are the installer's error codes, beside cli.Internal: split by what
// the caller does next.
var Codes cli.Codes

var (
	CodeUsage = Codes.Add("usage", "the command line is wrong (exit 2)",
		"--help lists the words and their options")
	CodeBaseDirUnknown = Codes.Add("base_dir_unknown", "a base directory cannot be found: "+basedir.VarHome+" is unset or not an absolute path ("+basedir.VarLocalAppData+" on Windows); nothing was written",
		"set "+basedir.VarHome+" to an absolute path ("+basedir.VarLocalAppData+" on Windows), then run "+SameCommand)
	CodeNoSource = Codes.Add("no_source", "no release directory to install from: --from was not given, or what it names is not a directory; nothing was written",
		"run "+InstallLine)
	CodeReleaseTooNew = Codes.Add("release_too_new", "the release's FORMAT names a release format newer than this installer reads (details: format, the release's lowest reader version, and supported, this installer's); nothing else of the release was read, nothing was written",
		"run "+InstallLine)
	CodeReleaseDamaged = Codes.Add("release_damaged", "SHA256SUMS does not vouch for FORMAT or a program of this platform: a byte changed, its line missing, the file cut short, FORMAT missing or not one number, or SHA256SUMS itself missing or unreadable as shasum -a 256 output; nothing was written",
		"run "+InstallLine)
	CodeReleaseUnexpected = Codes.Add("release_unexpected", "a program's build information is not what is expected — another main package, another platform, no commit, built from a modified tree, the programs from different commits — or the release lacks a program for this platform; nothing was written",
		"run "+InstallLine)
	CodeReleaseWontStart = Codes.Add("release_wont_start", "the release's root does not start: run where it lies with --version, it does not end by itself with 0 within the limit (details: path); nothing was installed",
		"run "+InstallLine)
	CodeTargetNotOurs = Codes.Add("target_not_ours", "a path the install takes holds something it did not install (details: path and kind); nothing was written but the lock",
		"move away or remove what details.path names if it is not needed (the installer never replaces what it did not put there), then run "+SameCommand)
	CodeWordClaimed = Codes.Add("word_claimed", "another component's manifest claims a word the install registers (details: word and component); nothing was written but the lock",
		"uninstall the component named in details.component, then run "+SameCommand)
	CodeBusy = Codes.Add("busy", "another install or uninstall holds the lock and did not end within the wait (details: lock and wait); nothing was written",
		"wait until the other install or uninstall has ended, then run "+SameCommand)
	CodeRecordUnreadable = Codes.Add("record_unreadable", "the install record cannot be read, is not JSON, or lacks its versions, its files or a usable path or fingerprint of one; nothing was installed or removed",
		"remove by hand the paths the record named in details.path lists, which are what the installer put down, and the record itself, then run "+SameCommand)
	CodeRecordTooNew = Codes.Add("record_too_new", "the install record was written by a newer installer (details: its versions and this one's); nothing was installed or removed",
		"run "+InstallLine)
	CodeRecordMissing = Codes.Add("record_missing", "an uninstall found something where a program of mingos goes (details: path) that no install record names: there is no record, or it is that of a home at another path; nothing was removed",
		"no record says what is the installer's to remove: if details.path is a program of mingos, remove it by hand")
	CodeSelfUninstall = Codes.Add("self_uninstall", "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"run "+UninstallLine)
	CodeIOFailed = Codes.Add("io_failed", "reading or writing the file system failed (details: path, error); an install or uninstall that fails half way stops there and takes nothing back: the next run finishes it",
		"fix what details.error says about details.path, then run "+SameCommand)
)

// IOFailed is the error for a file system operation op on path.
func IOFailed(op, path string, err error) *cli.Error {
	return CodeIOFailed.Fail(map[string]string{"op": op, "path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}
