// Package failure is the one table of the release tool's error codes.
// Every other package of the tool reports a failure as an *Error carrying
// one of these codes; the command prints it as the error object.
package failure

import (
	"fmt"

	"github.com/mingosx/mingos/shared/basedir"
)

// Code is an error code, the "code" of an error object. Codes are split by
// what the caller does next.
//
//mingos:enum
type Code string

// The error codes; the table below describes each.
const (
	Usage                Code = "usage"
	ConfirmationRequired Code = "confirmation_required"
	MissingTool          Code = "missing_tool"
	NoWordList           Code = "no_word_list"
	NoCacheBase          Code = "no_cache_base"
	NoToken              Code = "no_token"
	WrongAccount         Code = "wrong_account"
	UnknownCommit        Code = "unknown_commit"
	MainOutOfSync        Code = "main_out_of_sync"
	NotMainHead          Code = "not_main_head"
	VerdictFailed        Code = "verdict_failed"
	BuildFailed          Code = "build_failed"
	ForbiddenContent     Code = "forbidden_content"
	TagTaken             Code = "tag_taken"
	SeveralDrafts        Code = "several_drafts"
	PublishedMismatch    Code = "published_mismatch"
	PublishIncomplete    Code = "publish_incomplete"
	PublishIndeterminate Code = "publish_indeterminate"
	GitFailed            Code = "git_failed"
	GitHubFailed         Code = "github_failed"
	IOFailed             Code = "io_failed"
	Internal             Code = "internal"
)

// Info is what the self-description says about one code.
type Info struct {
	Code    Code   `json:"code"`
	Meaning string `json:"meaning"`
	Hint    string `json:"hint"`
}

// Table is every code with its meaning and the caller's next step.
var Table = []Info{
	{Usage, "the command line is wrong (exit 2)", "--help lists the commands and their options"},
	{ConfirmationRequired, "publish was given neither --dry-run nor --yes; nothing was read or written",
		"run publish <commit> --dry-run, show what it lists, then publish <commit> --yes"},
	{MissingTool, "git, go or gh is not on PATH (details.tool)", "put the directory holding it on PATH"},
	{NoWordList, "MINGOS_FORBIDDEN_WORDS_FILE is unset, not an absolute path, unreadable, not of the list's format, or holds no word: the products cannot be scanned, so nothing is put out",
		"set MINGOS_FORBIDDEN_WORDS_FILE to the private word list"},
	{NoCacheBase, "no cache base directory for the fixed release directory: " + basedir.VarHome + " is unset or not an absolute path (and " + basedir.VarXDGCacheHome + " holds none)",
		"set " + basedir.VarHome + " to an absolute path"},
	{NoToken, "GH_TOKEN is unset or empty; GITHUB_TOKEN and a login gh has stored do not count: they may belong to another account",
		"give the machine account's token in GH_TOKEN, in the environment"},
	{WrongAccount, "the token in GH_TOKEN belongs to another account than the studio's machine account (details: login, want); nothing was written on GitHub",
		"give the machine account's token in GH_TOKEN"},
	{UnknownCommit, "the commit named is not in the main checkout (the working directory's repository)",
		"name a commit, branch or tag the main checkout holds"},
	{MainOutOfSync, "local main is not the remote's main (details: local, remote); nothing was written on GitHub",
		"push or pull until both name the same commit, then run again"},
	{NotMainHead, "the commit named is not main's head (details: commit, main); only main's head is published",
		"publish main's head, or merge into main first"},
	{VerdictFailed, "go tool mingos-test verdict did not pass on the commit (details: exit, verdict); nothing was written on GitHub",
		"run the verdict on the commit, fix what it reports, then publish the fixed commit"},
	{BuildFailed, "a clean clone of the commit could not be built into a release: the clone, a go build, a program's build information, or the root's and the installer's --version (details say which); nothing was put out",
		"fix what details say, then run again"},
	{ForbiddenContent, "a product holds a word of the list, /Users/, /home/ or the build machine's home (details.files); nothing was put out",
		"remove it from the code, commit, then build or publish that commit"},
	{TagTaken, "the tag exists on the remote and names another commit (details: tag, names); found before any write, or before the call that would make the release public: nothing is public",
		"raise the version constant in a commit of its own, then publish that commit"},
	{SeveralDrafts, "several drafts carry the tag, so which one gh acts on is undefined (details.drafts); nothing was written on GitHub",
		"delete the drafts that are not wanted on the release page, then run again"},
	{PublishedMismatch, "the release is public and differs from the build (details.differences): either it was found so before anything was written (details.made_public false), or this run made it public and read it back so (details.made_public true) — it is public now either way, and this tool never changes it",
		"look at the release page named in details.url"},
	{PublishIncomplete, "an upload failed, a draft read back differs from the build (assets, tag, target), or the call that makes it public did not take effect as read back (details): the release is a draft and nothing is public",
		"run the same publish again: it keeps what is right and finishes the rest"},
	{PublishIndeterminate, "the call that makes the release public was made, and the release (or its tag) could not be read back (details: call, read_back): it may be public or still a draft",
		"run the same publish again: it reads where the release stands — already_published if it is public and as built, otherwise it finishes the draft"},
	{GitFailed, "git failed in the main checkout or reading the remote (details: args, exit, stderr)", "fix what details.stderr says, then run again"},
	{GitHubFailed, "gh reported a failure before the call that makes the release public (details: args, exit, stderr, GitHub's own body when it sent one): nothing is public; a draft may hold part of the release",
		"fix what details say, then run again"},
	{IOFailed, "reading or writing the file system failed (details: op, path, error)", "fix what details.error says, then run again"},
	{Internal, "a bug in the release tool (exit 4)", CrashHint},
}

// CrashHint is the next step after a bug.
const CrashHint = "report it at https://github.com/mingosx/mingos/issues with the message"

// Error is a failure the tool reports as its error object.
type Error struct {
	Code    Code
	Message string
	Hint    string // the next step for this case; "" for the table's
	Details any    // nil when there are none
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// New builds an *Error.
func New(code Code, details any, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Details: details}
}

// IO is the error for a file system operation op on path.
func IO(op, path string, err error) *Error {
	return New(IOFailed, map[string]string{"op": op, "path": path, "error": err.Error()}, "%s %s: %v", op, path, err)
}

// HintFor is the hint of e: its own, else its code's row.
func HintFor(e *Error) string {
	if e.Hint != "" {
		return e.Hint
	}
	for _, r := range Table {
		if r.Code == e.Code {
			return r.Hint
		}
	}
	panic("failure: error code without a row in the table: " + string(e.Code))
}
