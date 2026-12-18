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
	OutNotEmpty          Code = "out_not_empty"
	UnknownCommit        Code = "unknown_commit"
	BuildFailed          Code = "build_failed"
	ForbiddenContent     Code = "forbidden_content"
	NoToken              Code = "no_token"
	WrongActor           Code = "wrong_actor"
	NotMainRef           Code = "not_main_ref"
	NotRunCommit         Code = "not_run_commit"
	NotOnMain            Code = "not_on_main"
	NoCIGate             Code = "no_ci_gate"
	ReleaseDamaged       Code = "release_damaged"
	TagTaken             Code = "tag_taken"
	DraftUnverified      Code = "draft_unverified"
	NoGreenDraft         Code = "no_green_draft"
	DraftMismatch        Code = "draft_mismatch"
	SumsMismatch         Code = "sums_mismatch"
	WorkflowsChanged     Code = "workflows_changed"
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
// meaning says only what the run did and read before it stopped. An error
// of draft or publish-draft carries run, every write call the run made on
// GitHub; nothing in run asserts where a release stands now.
var Table = []Info{
	{Usage, "the command line is wrong (exit 2); nothing was run", "--help lists the commands and their options"},
	{ConfirmationRequired, "publish-draft was given neither --dry-run nor --yes; the run read and wrote nothing",
		"run the same publish-draft with --dry-run to see it checked, then with --yes to publish"},
	{MissingTool, "git, go or gh is not on PATH (details.tool); the run read and wrote nothing", "put the directory holding it on PATH"},
	{NoWordList, "MINGOS_FORBIDDEN_WORDS_FILE is unset, not an absolute path, unreadable within its time limit, not of the list's format, or holds no word: the products cannot be scanned; the run wrote nothing",
		"set MINGOS_FORBIDDEN_WORDS_FILE to the private word list (/dev/stdin with the list on standard input)"},
	{NoCacheBase, "no cache base directory for the fixed release directory: " + basedir.VarHome + " is unset or not an absolute path (and " + basedir.VarXDGCacheHome + " holds none); the run wrote nothing",
		"set " + basedir.VarHome + " to an absolute path, or give build --out"},
	{OutNotEmpty, "build --out names a directory that holds something: build puts a release only into a directory that is not there yet or is empty, never in place of what it did not write (details.dir); the run wrote nothing",
		"name a directory that is not there yet"},
	{UnknownCommit, "the commit named is not in the main checkout (the working directory's repository); the run wrote nothing",
		"name a commit, branch or tag the main checkout holds"},
	{BuildFailed, "the commit could not be built into a release: a go build, a program's build information, or the root's and the installer's --version — not the same, or not three numbers without a suffix (details say which); the run left the release directory as it was and nothing beside it",
		"fix what details say, then run again"},
	{ForbiddenContent, "a program holds a word of the list (named by its line), /Users/, /home/ or the build machine's home (details: files, findings); the run left the release directory as it was and nothing beside it",
		"remove it from the code, commit, then build that commit"},
	{NoToken, "GH_TOKEN is unset or empty; GITHUB_TOKEN and a login gh has stored do not count: they may belong to another account; the run called nothing on GitHub",
		"give the run's own token in GH_TOKEN (on a hosted runner: the job's github.token)"},
	{WrongActor, "the account that triggered this run (GITHUB_TRIGGERING_ACTOR, details.actor) is not the studio's machine account, or none is given; the run wrote nothing",
		"trigger the workflow, and rerun it, as the machine account"},
	{NotMainRef, "the run is not on the main branch (GITHUB_REF, details.ref); the run wrote nothing",
		"run the workflow on main"},
	{NotRunCommit, "the draft stage names another commit than the run's own (details: commit, run_commit); the run wrote nothing",
		"run the draft stage with commit set to main's head, the commit the run checks out"},
	{NotOnMain, "the commit is not on the remote's main (not its head, not an ancestor of it, or not known to GitHub; details.commit); the run wrote nothing",
		"name a commit of main"},
	{NoCIGate, "the commit carries no successful check gate of a run of .github/workflows/ci.yml — the latest attempt of a ci.yml run on it counts; a commit status or a check of another workflow or app named gate does not (details.commit); the run wrote nothing",
		"merge the commit through the merge queue, which runs ci.yml on it, then run again"},
	{ReleaseDamaged, "the release directory given to draft is not the release's files (FORMAT, SHA256SUMS and the eight programs, nothing else) each vouched for by SHA256SUMS (details: dir, problems); the run wrote nothing",
		"build the release again into a new directory and give that one"},
	{TagTaken, "the remote holds the release's tag already, or a public release carries it, and it is not the release he saw published on the commit (details: tag, names — the commit the tag names, release); the run wrote nothing",
		"raise the version in a commit of its own and release that commit; a published version is never released again"},
	{DraftUnverified, "the draft was made and its files uploaded, but the draft read back does not prove the release: a file missing or more, an upload not whole, no server fingerprint, or another one (details.differences); or its title, notes or prerelease mark not the fixed page it was created with, byte for byte (details.page: each field, what GitHub stored, what was sent); the draft is left as it is and never made public",
		"files: run the draft stage again — it deletes every draft of the tag first; the page: the error's own hint says to change the code, a rerun fails the same way"},
	{NoGreenDraft, "no run of .github/workflows/release.yml dispatched on main with the title draft <commit> ended in success with every attempt triggered by the machine account and an unexpired draft-id artifact (details.commit); the run wrote nothing",
		"run the draft stage on the commit, and publish once it is green"},
	{DraftMismatch, "the draft id given is not one a green draft run handed over, or that draft is not the one draft of its tag now on the commit, holding exactly the release's ten files whose server fingerprints its SHA256SUMS names, with the fixed page's title and notes and not a prerelease (details: draft_id, differences); the run wrote nothing",
		"run the draft stage again and show the new draft before publishing it"},
	{SumsMismatch, "the draft's SHA256SUMS is not the one whose sha256 was given (details: want, got); the run wrote nothing",
		"show the draft's SHA256SUMS again and publish with its sha256"},
	{WorkflowsChanged, "between the commit and main's head something under .github/workflows/ changed, or compare could not show that nothing did (details: files): GitHub refuses the run's token any change of a release on such a commit, so the run wrote nothing",
		"draft and publish main's head again"},
	{PublishedMismatch, "the release read back after the call making it public is public and not as published must be on what cannot be put right on it — not immutable, the tag read on another commit, its files not the release's ten as SHA256SUMS names them (details: release, url, differences); its title, notes, prerelease mark and latest are not judged; nothing more was written",
		"look at the release page in details.url; a public release is not changed: fix what is wrong in a new version"},
	{PublishIncomplete, "the release read back after the call making it public is still a draft: the call took no effect (details: release, call); run.wrote lists the call",
		"run the same publish-draft again: it reads first"},
	{PublishIndeterminate, "the call making the release public was made and its outcome is not known yet (details: release, call, unread, read_back): with unread release, the release could not be read back — whether it is public is not known; with unread tag, the release reads back public with its files and immutable as published (details.url) — both judged — and its tag could not be read (details.read_back) or is not there yet — whether it is on the commit is not known",
		"run the same publish-draft again once GitHub answers: it reads first — already_published when the release is public with its tag on the commit, tag_taken when the tag is still missing or elsewhere"},
	{GitFailed, "git failed in the main checkout or the clone (details: args, exit, stderr)",
		"fix what details.stderr says, then run the same command again"},
	{GitHubFailed, "a gh call failed (details: args, exit, stderr, GitHub's own body when it sent one); run.wrote lists what the run wrote on GitHub, the failed call marked when it was a write",
		"fix what details say, then run the same command again: draft deletes the drafts of its tag first, publish-draft reads first"},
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
