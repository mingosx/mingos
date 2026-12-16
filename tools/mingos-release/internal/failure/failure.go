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

// Table is every code with its meaning and the caller's next step. A
// meaning says only what the run did and read before it stopped; where it
// read the release, that reading is in the error's details. A publish's
// error carries run, every write call the run made on GitHub. No meaning,
// and nothing in run, asserts where a release on GitHub stands now: the
// hint points at the release page, or at running the same publish again,
// which reads before it writes.
var Table = []Info{
	{Usage, "the command line is wrong (exit 2); nothing was run", "--help lists the commands and their options"},
	{ConfirmationRequired, "publish was given neither --dry-run nor --yes; the run read and wrote nothing",
		"run publish <commit> --dry-run, show what it lists, then publish <commit> --yes"},
	{MissingTool, "git, go or gh is not on PATH (details.tool); the run read and wrote nothing", "put the directory holding it on PATH"},
	{NoWordList, "MINGOS_FORBIDDEN_WORDS_FILE is unset, not an absolute path, unreadable, not of the list's format, or holds no word: the products cannot be scanned; the run wrote nothing",
		"set MINGOS_FORBIDDEN_WORDS_FILE to the private word list"},
	{NoCacheBase, "no cache base directory for the fixed release directory: " + basedir.VarHome + " is unset or not an absolute path (and " + basedir.VarXDGCacheHome + " holds none); the run wrote nothing",
		"set " + basedir.VarHome + " to an absolute path"},
	{NoToken, "GH_TOKEN is unset or empty; GITHUB_TOKEN and a login gh has stored do not count: they may belong to another account; the run wrote nothing",
		"give the machine account's token in GH_TOKEN, in the environment"},
	{WrongAccount, "the token in GH_TOKEN belongs to another account than the studio's machine account (details: login, want); the run read that and wrote nothing on GitHub",
		"give the machine account's token in GH_TOKEN"},
	{UnknownCommit, "the commit named is not in the main checkout (the working directory's repository); the run wrote nothing",
		"name a commit, branch or tag the main checkout holds"},
	{MainOutOfSync, "local main is not the remote's main (details: local, remote, as the run read them); the run wrote nothing on GitHub",
		"push or pull until both name the same commit, then run again"},
	{NotMainHead, "the commit named is not main's head (details: commit, main); only main's head is published; the run wrote nothing on GitHub",
		"publish main's head, or merge into main first"},
	{VerdictFailed, "go tool mingos-test verdict did not pass on the commit (details: exit, verdict); the run wrote nothing on GitHub or in the fixed release directory",
		"run the verdict on the commit, fix what it reports, then publish the fixed commit"},
	{BuildFailed, "the commit could not be built into a release: a go build, a program's build information, or the root's and the installer's --version (details say which); the run wrote nothing on GitHub and left the fixed release directory as it was",
		"fix what details say, then run again"},
	{ForbiddenContent, "a program holds a word of the list, /Users/, /home/ or the build machine's home (details: files, findings); the run wrote nothing on GitHub and left the fixed release directory as it was",
		"remove it from the code, commit, then build or publish that commit"},
	{TagTaken, "the remote's tag names another commit (details: tag, names, as the run read them); the run stopped there, before any call making the release public — run.wrote lists what it wrote on GitHub before (nothing when it read this before any write)",
		"raise the version constant in a commit of its own, then publish that commit; to see the release of the tag, read the release page"},
	{SeveralDrafts, "the run read several drafts carrying the tag, so which one gh acts on is undefined (details.drafts); it wrote nothing on GitHub",
		"delete the drafts that are not wanted on the release page, then run again"},
	{PublishedMismatch, "the run read the release public and different from the build (details: url, differences, read) — read before any write (details.read before_any_write; the run wrote nothing on GitHub), or read back after the run's call making it public (after_the_publishing_call); after either reading it writes nothing more",
		"look at the release page in details.url; when details.read is after_the_publishing_call and the only difference is the remote's tag, run the same publish again first: on GitHub it only reads on that path, and reports already_published once the tag is there"},
	{PublishIncomplete, "the run stopped before it read the release back public as built: an upload failed (details.gh), the draft read back before the publishing call differs from what is to be published (details.differences), or the release read back after the publishing call is a draft (details.url); run.wrote lists what it wrote",
		"run the same publish again: it reads where the release stands first, keeps what is right and finishes the rest"},
	{PublishIndeterminate, "the run made the call that makes the release public and could not read the outcome back whole (details: call, read_back, unread): with unread release, the release could not be read and the run knows nothing of whether it is public; with unread tag, the run read the release public and as built (details.url) and could not read the remote's tag",
		"look at the release page, or run the same publish again: it reads first — already_published when the release is public, as built and its tag on the commit; published_mismatch when it is public and differs or its tag is not there yet; otherwise it finishes the draft"},
	{GitFailed, "git failed in the main checkout or reading the remote (details: args, exit, stderr); for publish, run.wrote lists what the run wrote on GitHub before",
		"fix what details.stderr says, then run the same command again: publish reads where the release stands before it writes"},
	{GitHubFailed, "a gh call failed (details: args, exit, stderr, GitHub's own body when it sent one); run.wrote lists what the run wrote on GitHub, the failed call marked when it was a write",
		"fix what details say, then run the same publish again: it reads where the release stands before it writes"},
	{IOFailed, "reading or writing the file system failed (details: op, path, error — where the old release directory is left, when it is)", "fix what details.error says, then run again"},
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
	Run     any    // a publish's write calls on GitHub (publish.Trace); nil for other commands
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
