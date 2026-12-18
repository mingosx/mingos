// Package program is what the installer, mingos-install, says about
// itself: its name, its identity, and the one table of its error codes.
// Every other package of the installer reports a failure as an *Error
// carrying one of these codes.
package program

import (
	"fmt"
	"runtime/debug"

	format "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

// Name is the installer's program name: the "program" of every output and
// the start of its file name in a release directory.
const Name = format.InstallerName

// Identity is what every output of the installer says about the installer
// itself; --version prints it alone. Other programs read it, so its one
// definition is the published one (install/contract).
type Identity = format.Identity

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
//
//mingos:enum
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

// row is one code's line of the table: its meaning, what to fix, and
// whether the next step ends by running the command again. That last
// command is a slot: "the same command" unless the error names the one that
// still reaches the installer (Error.Again).
type row struct {
	code    Code
	meaning string
	fix     string
	again   bool
}

// codeTable is the one table of the error codes: every Code has its row.
var codeTable = []row{
	{CodeUsage, "the command line is wrong (exit 2)",
		"--help lists the words and their options; the error's own hint names the command where it was typed", false},
	{CodeBaseDirUnknown, "a base directory cannot be found: " + basedir.VarHome + " is unset or not an absolute path (" + basedir.VarLocalAppData + " on Windows); nothing was written",
		"set " + basedir.VarHome + " to an absolute path (" + basedir.VarLocalAppData + " on Windows)", true},
	{CodeNoSource, "no release directory to install from: --from was not given and the install record names none, or the one given or recorded is not a directory; nothing was written but the lock",
		"get a release as README says, " + Readme + ", and install from it with its own installer; the error's own hint says how on this machine", false},
	{CodeReleaseTooNew, "the release's FORMAT names a release format newer than this installer reads (details: format, the release's lowest reader version, and supported, this installer's); nothing else of the release was read, nothing was written but the lock",
		"install that release with its own installer; the error's own hint names the command", false},
	{CodeReleaseDamaged, "SHA256SUMS does not vouch for FORMAT or a program of this platform: a byte changed, its line missing, the file cut short, FORMAT missing or not one number, or SHA256SUMS itself missing or unreadable as shasum -a 256 output; nothing was written but the lock",
		"build the release directory again", true},
	{CodeReleaseUnexpected, "a program's build information is not what is expected — another main package, another platform, no commit, built from a modified tree, the two programs from different commits — or the release holds no program for this platform; nothing was written but the lock",
		"build both programs for this platform from one committed, clean checkout with -buildvcs=true", true},
	{CodeReleaseWontStart, "a program placed in its temporary file does not start right: its --version exits non-zero, does not end within the limit, or names another program or commit; the installed files are untouched and the install record is as it was",
		"build the release directory again from a checkout whose programs start", true},
	{CodeTargetNotOurs, "a path the install takes holds something it did not install (details: path and kind); nothing was written but the lock",
		"move away or remove what details.path names if it is not needed (the installer never replaces what it did not put there)", true},
	{CodeWordClaimed, "another component's manifest claims install or uninstall (details: word and component); nothing was written but the lock",
		"uninstall the component named in details.component", true},
	{CodeBusy, "another install or uninstall holds the lock and did not end within the wait (details: lock and wait); nothing was written",
		"wait until the other install or uninstall has ended", true},
	{CodeRecordUnreadable, "the install record cannot be read, is not JSON, or holds what format version 1 does not know; nothing was written but the lock",
		"look at the record named in details.path; the paths it lists are what the installer put down, which can be removed by hand", false},
	{CodeRecordTooNew, "the install record was written by a newer installer (details: its versions and this one's); nothing was written but the lock",
		"run the installer that wrote it: the one at the installed place, or a newer release's", false},
	{CodeIOFailed, "reading or writing the file system failed (details: path, error); an install stopped before its first rename is undone, one stopped after it is finished by running it again",
		"fix what details.error says about details.path", true},
	{CodeInternal, "a bug in the installer (exit 4)", CrashHint, false},
}

// CodeTable is the table as --help lists it, each hint with the command to
// run again written as "the same command".
func CodeTable() []CodeInfo {
	var out []CodeInfo
	for _, r := range codeTable {
		out = append(out, CodeInfo{Code: r.code, Meaning: r.meaning, Hint: r.hint("")})
	}
	return out
}

func (r row) hint(again string) string {
	if !r.again {
		return r.fix
	}
	if again == "" {
		again = "the same command"
	}
	return r.fix + ", then run " + again
}

// Readme is where a machine with no release directory learns to get one:
// the repository's README, whose steps download a release and install it.
const Readme = "https://github.com/mingosx/mingos#readme"

// CrashHint is the next step after a bug; the crash exit uses it as it is,
// so a bug is reported the same way even when the table itself is wrong.
const CrashHint = "report it at https://github.com/mingosx/mingos/issues with the message"

// Error is a failure the installer reports as its error object.
type Error struct {
	Code    Code
	Message string
	Hint    string // the whole next step for this case; "" for the table's
	Again   string // the command to run again when it is not the same one; "" for the same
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

// HintFor is the hint of e: its own, else its code's row with the command
// to run again filled in.
func HintFor(e *Error) string {
	if e.Hint != "" {
		return e.Hint
	}
	for _, r := range codeTable {
		if r.code == e.Code {
			return r.hint(e.Again)
		}
	}
	panic("program: error code without a row in the table: " + string(e.Code))
}
