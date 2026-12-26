// Package program is what the installer, mingos-install, says about
// itself: its name, its identity, and the one table of its error codes.
// Every other package of the installer reports a failure as an *Error
// carrying one of these codes.
package program

import (
	"fmt"
	"runtime/debug"

	"github.com/mingosx/mingos/shared/basedir"
)

// Name is the installer's program name: the "program" of every output and
// the start of its file name in a release directory.
const Name = "mingos-install"

// Identity is what every output of the installer says about the installer
// itself; --version prints it alone.
type Identity struct {
	Program  string `json:"program"` // always Name
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit it was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// NewIdentity is the installer's identity: its version constant and what
// the build recorded about its source.
func NewIdentity(version string, info *debug.BuildInfo) Identity {
	id := Identity{Program: Name, Version: version}
	if info == nil {
		return id
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			id.Commit = s.Value
		case "vcs.modified":
			modified := s.Value == "true"
			id.Modified = &modified
		}
	}
	return id
}

// Code is an error code of the installer, the "code" of its error objects.
// Codes are split by what the caller does next.
type Code string

// The installer's error codes; the table below describes each.
const (
	CodeUsage             Code = "usage"
	CodeBaseDirUnknown    Code = "base_dir_unknown"
	CodeNoSource          Code = "no_source"
	CodeReleaseTooNew     Code = "release_too_new"
	CodeReleaseDamaged    Code = "release_damaged"
	CodeReleaseUnexpected Code = "release_unexpected"
	CodeReleaseWontStart  Code = "release_wont_start"
	CodeTargetNotOurs     Code = "target_not_ours"
	CodeWordClaimed       Code = "word_claimed"
	CodeBusy              Code = "busy"
	CodeRecordUnreadable  Code = "record_unreadable"
	CodeRecordTooNew      Code = "record_too_new"
	CodeRecordMissing     Code = "record_missing"
	CodeSelfUninstall     Code = "self_uninstall"
	CodeIOFailed          Code = "io_failed"
	CodeInternal          Code = "internal"
)

// CodeInfo is what the self-description says about one error code: when
// it is reported and the caller's next step.
type CodeInfo struct {
	Code    Code   `json:"code"`
	Meaning string `json:"meaning"`
	Hint    string `json:"hint"`
}

// row is one code's line of the table: its meaning, what to fix, and the
// command that ends the next step.
type row struct {
	code    Code
	meaning string
	fix     string // "" when running the command is the whole step
	run     string // "" when there is none to run
}

// sameCommand is the command the caller typed.
const sameCommand = "the same command"

// codeTable is the one table of the error codes: every Code has its row.
var codeTable = []row{
	{CodeUsage, "the command line is wrong (exit 2)",
		"--help lists the words and their options; the error's own hint names the command where it was typed", ""},
	{CodeBaseDirUnknown, "a base directory cannot be found: " + basedir.VarHome + " is unset or not an absolute path (" + basedir.VarLocalAppData + " on Windows); nothing was written",
		"set " + basedir.VarHome + " to an absolute path (" + basedir.VarLocalAppData + " on Windows)", sameCommand},
	{CodeNoSource, "no release directory to install from: --from was not given, or what it names is not a directory; nothing was written",
		"", InstallLine},
	{CodeReleaseTooNew, "the release's FORMAT names a release format newer than this installer reads (details: format, the release's lowest reader version, and supported, this installer's); nothing else of the release was read, nothing was written",
		"", InstallLine},
	{CodeReleaseDamaged, "SHA256SUMS does not vouch for FORMAT or a program of this platform: a byte changed, its line missing, the file cut short, FORMAT missing or not one number, or SHA256SUMS itself missing or unreadable as shasum -a 256 output; nothing was written",
		"", InstallLine},
	{CodeReleaseUnexpected, "a program's build information is not what is expected — another main package, another platform, no commit, built from a modified tree, the programs from different commits — or the release lacks a program for this platform; nothing was written",
		"", InstallLine},
	{CodeReleaseWontStart, "the release's root does not start: run where it lies with --version, it does not end by itself with 0 within the limit (details: path); nothing was installed",
		"", InstallLine},
	{CodeTargetNotOurs, "a path the install takes holds something it did not install (details: path and kind); nothing was written but the lock",
		"move away or remove what details.path names if it is not needed (the installer never replaces what it did not put there)", sameCommand},
	{CodeWordClaimed, "another component's manifest claims a word the install registers (details: word and component); nothing was written but the lock",
		"uninstall the component named in details.component", sameCommand},
	{CodeBusy, "another install or uninstall holds the lock and did not end within the wait (details: lock and wait); nothing was written",
		"wait until the other install or uninstall has ended", sameCommand},
	{CodeRecordUnreadable, "the install record cannot be read, is not JSON, or lacks its versions, its files or a usable path or fingerprint of one; nothing was installed or removed",
		"remove by hand the paths the record named in details.path lists, which are what the installer put down, and the record itself", sameCommand},
	{CodeRecordTooNew, "the install record was written by a newer installer (details: its versions and this one's); nothing was installed or removed",
		"", InstallLine},
	{CodeRecordMissing, "an uninstall found something where a program of mingos goes (details: path) that no install record names: there is no record, or it is that of a home at another path; nothing was removed",
		"no record says what is the installer's to remove: if details.path is a program of mingos, remove it by hand", ""},
	{CodeSelfUninstall, "Windows only: the installed installer was asked to uninstall, and Windows removes no program that is running; nothing was removed",
		"", UninstallLine},
	{CodeIOFailed, "reading or writing the file system failed (details: path, error); an install or uninstall that fails half way stops there and takes nothing back: the next run finishes it",
		"fix what details.error says about details.path", sameCommand},
	{CodeInternal, "a bug in the installer (exit 4)", CrashHint, ""},
}

// CodeTable is the table as --help lists it.
func CodeTable() []CodeInfo {
	var out []CodeInfo
	for _, r := range codeTable {
		out = append(out, CodeInfo{Code: r.code, Meaning: r.meaning, Hint: r.hint("")})
	}
	return out
}

// hint is the next step, with instead in place of the command to run, when
// there is one, unless it is "".
func (r row) hint(instead string) string {
	run := r.run
	if run != "" && instead != "" {
		run = instead
	}
	switch {
	case run == "":
		return r.fix
	case r.fix == "":
		return "run " + run
	}
	return r.fix + ", then run " + run
}

// CrashHint is the next step after a bug; the crash exit uses it as it is,
// so a bug is reported the same way even when the table itself is wrong.
const CrashHint = "report it at https://github.com/mingosx/mingos/issues with the message"

// Error is a failure the installer reports as its error object.
type Error struct {
	Code    Code
	Message string
	Hint    string // the whole next step for this case; "" for the table's
	Details any    // nil when there are none
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Fail builds an *Error.
func Fail(code Code, details any, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Details: details}
}

// IOFailed is the error for a file system operation op on path.
func IOFailed(op, path string, err error) *Error {
	return Fail(CodeIOFailed, map[string]string{"op": op, "path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}

// HintFor is the hint of e: its own, else its code's row, ending in the
// command instead when that is not "" and the row ends in one.
func HintFor(e *Error, instead string) string {
	if e.Hint != "" {
		return e.Hint
	}
	for _, r := range codeTable {
		if r.code == e.Code {
			return r.hint(instead)
		}
	}
	panic("program: error code without a row in the table: " + string(e.Code))
}
