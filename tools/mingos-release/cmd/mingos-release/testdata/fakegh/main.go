// Command fakegh stands in for the GitHub CLI, gh, in the release tool's
// tests (intent 替身「GitHub 一侧用 PATH 前置的假 `gh`」). The harness builds it as a
// module of its own and puts a wrapper named gh first on PATH; the wrapper
// sets FAKEGH_STATE (the directory holding state.json and calls.jsonl),
// FAKEGH_REMOTE (the bare repository standing for GitHub's git side) and
// FAKEGH_GIT (the real git, by absolute path).
//
// It knows one repository, the one in state.json ("repo"), and copies the
// surface and shapes of gh 2.106.1 as read on 2026-12-16 from its --help,
// its source (cli/cli v2.106.1) and real read-only calls against public
// repositories. What it does, and where it is less tidy than a perfect
// world because GitHub is:
//
//   - Authentication: GH_TOKEN, then GITHUB_TOKEN (an empty value counts as
//     none). None: gh falls back to the login it has stored ("takes
//     precedence over previously stored credentials"); state.json's
//     stored_login says one is there — on the development machine it is
//     his own account — and the call then goes through as that account
//     (logged with token_ok false); with no stored login, exit 4 with gh's
//     "gh auth login" text. The state names the accounts tokens belong to:
//     the world's token (token_sha256) is the studio's machine account
//     (login); other_tokens are valid tokens of other accounts (his own,
//     say), whose calls go through as those accounts — GitHub lets the
//     owner write — logged with token_ok false. Any other token: "gh: Bad
//     credentials (HTTP 401)", exit 1. Every call is logged with the login
//     it ran as (account). gh api user answers {"login": …} for the token's
//     account. gh auth status (no flags) lists, as the real one does, the
//     environment's account as active and then every account stored in
//     the keyring (keyring) — on his machine the machine account and his
//     own — so its text names the machine account whichever token is in
//     the environment; its flags (--json …) are not copied.
//   - gh release create <tag> [files…] -R … [--draft[=bool]] [--target X]
//     [-t T] [-n N | -F file|-] [--latest[=bool]] [--verify-tag]
//     [--generate-notes] [-p]. With files and not --draft it does what gh
//     does: a draft first, the uploads, then publishes; a failed upload
//     deletes that draft (not a draft asked for with --draft, which keeps
//     what was uploaded). Two drafts may carry one tag name, as on GitHub.
//     Prints the release's html_url.
//   - gh release upload <tag> files… [--clobber]: an existing name without
//     --clobber is refused before anything is sent ("asset under the same
//     name already exists: [names]"); --clobber deletes the old asset first.
//   - gh release edit <tag> [--draft[=bool]] [--latest[=bool]] [-t] [-n|-F]
//     [--target] [--tag] [-p]; publishing a draft whose tag is not in the
//     bare repository creates the tag there at the target (the default
//     branch's head when there is none), as GitHub does; a tag already
//     there is left as it is (target_commitish: "Unused if the Git tag
//     already exists"). A target that is an abbreviated SHA is refused with
//     422 when the tag would be created from it — an inference from gh's
//     --target help ("branch or full commit SHA"), not seen on GitHub.
//     Prints the html_url.
//   - Latest: a release made public becomes the latest unless the call
//     says otherwise (--latest=false, make_latest "false"), as GitHub's
//     make_latest "Defaults to true for newly published releases"; a draft
//     or a prerelease is never latest ("Drafts and prereleases cannot be set
//     as latest").
//   - Every release command needs -R/--repo or GH_REPO (the tool runs in a
//     checkout whose remote is not GitHub, so gh cannot infer it).
//   - gh release delete <tag> [-y] [--cleanup-tag]; gh release delete-asset
//     <tag> <name> [-y].
//   - gh release view [<tag>] [--json fields] and gh release list [--json
//     fields] [--exclude-drafts] [-L n]: one compact JSON line, keys in
//     alphabetical order, a newline at the end; "release not found" on
//     stderr, exit 1, stdout empty. view finds a draft by its tag name, the
//     published release first. --jq and --template are not copied: the
//     stand-in refuses them, loudly.
//   - gh api <endpoint> [-X M] [-f k=v] [-F k=v] [-H h] [--paginate]
//     [--silent]: GET repos/{o}/{r}/releases, …/releases/{id},
//     …/releases/{id}/assets, …/releases/tags/{tag} (published only),
//     …/releases/latest, …/releases/assets/{id}, …/git/ref/tags/{tag} and
//     …/git/refs/tags/{tag}; POST …/releases; PATCH …/releases/{id};
//     DELETE …/releases/{id} and …/releases/assets/{id}. The body is
//     printed as GitHub sends it, no newline at the end; a 4xx prints the
//     error body and "gh: <message> (HTTP <status>)" on stderr, exit 1.
//     {owner}/{repo} come from GH_REPO; without it, gh's message about the
//     git remotes, exit 1. A -f (string) value for a boolean field is a
//     422, as on GitHub.
//   - Asset digests are "sha256:<hex>" of the stored bytes. Faults the test
//     sets in state.json: fail_upload_after N — the upload after N
//     successful ones fails with HTTP 502 and leaves an empty asset in
//     state "starter" with a null digest, as GitHub's documentation says an
//     upstream failure may; corrupt [names] — the next upload of each name
//     stores bytes with the last one changed; null_digest [names] — the
//     next upload of each name is stored whole but reported with a null
//     digest (the OpenAPI schema allows it; whether a fresh draft asset
//     ever has one is not known); advance_main — another commit lands on
//     the remote's main inside the call that makes a release public, just
//     before GitHub creates the tag: as when another session pushes after
//     the tool's last look at main (no re-check can see it; only naming the
//     commit, or a tag already on it, keeps the tag right). The other
//     faults fire once (per name); lose_publish_reply "502" or "reset" — the
//     call that makes a release public takes effect and then fails, with
//     HTTP 502 or with a connection reset (no HTTP status at all), as when
//     the reply is lost on the way back (the caller cannot tell it
//     happened); "refused" — the same call fails with HTTP 502 before it
//     takes effect (the release stays a draft); reads_fail_after_publish
//     "502" or "reset" — once a call that would make a release public has
//     been made, every read (release view, release list, api GET but
//     /user) fails, with HTTP 502 or a connection reset, as when GitHub's
//     reads are down right after it, until the test clears it; writes still
//     go through.
//   - An update (PATCH) of a draft that does not name tag_name takes the
//     draft off its tag: it is left on its untagged-… placeholder and is
//     published under that name, as GitHub does (gh's edit.go always sends
//     tag_name for that reason; cli/cli#5422). gh release edit sends it, as
//     the real gh does.
//   - Uploads run one at a time, in the order given; the real gh runs five
//     at once and retries a 5xx itself. Of several drafts with one tag
//     name, view finds the first made; the real gh's pick is undefined.
//   - Anything else exits 1 with "fakegh: unsupported: …" on stderr and is
//     logged as unsupported: the stand-in never pretends to have done what
//     it does not know.
//
// Every call is appended to calls.jsonl: its arguments, whether it wrote,
// the operation, whether the token was right, and the exit code.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Asset struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Digest      string `json:"digest"` // "" for a null digest
	State       string `json:"state"`
	ContentType string `json:"content_type"`
	Created     string `json:"created"`
	Data        string `json:"data"` // file below the state directory holding the stored bytes
}

type Release struct {
	ID         int64    `json:"id"`
	Tag        string   `json:"tag"`
	Target     string   `json:"target"`
	Name       string   `json:"name"`
	Body       string   `json:"body"`
	Draft      bool     `json:"draft"`
	Prerelease bool     `json:"prerelease"`
	Latest     bool     `json:"latest"` // the repository's latest release
	Created    string   `json:"created"`
	Published  string   `json:"published"`
	Untagged   string   `json:"untagged"` // the draft's untagged-… name
	Assets     []*Asset `json:"assets"`
}

type Faults struct {
	FailUploadAfter  *int     `json:"fail_upload_after,omitempty"`
	Corrupt          []string `json:"corrupt,omitempty"`
	NullDigest       []string `json:"null_digest,omitempty"`
	AdvanceMain      bool     `json:"advance_main,omitempty"`
	LosePublishReply string   `json:"lose_publish_reply,omitempty"`
	// ReadsFailAfterPublish: once a call that would make a release public
	// has been made, every read fails with HTTP 502 until the test clears
	// it (PublishTried records that the call was made).
	ReadsFailAfterPublish string `json:"reads_fail_after_publish,omitempty"`
	PublishTried          bool   `json:"publish_tried,omitempty"`
}

type State struct {
	Repo        string            `json:"repo"`
	StoredLogin bool              `json:"stored_login"`
	TokenSHA    string            `json:"token_sha256"`
	Login       string            `json:"login"`        // the account of token_sha256
	OtherTokens map[string]string `json:"other_tokens"` // sha256 of a token → its account
	StoredName  string            `json:"stored_name"`  // the account of the stored login, the active one
	Keyring     []string          `json:"keyring"`      // every account gh has stored, the active first
	NextID      int64             `json:"next_id"`
	Uploaded    int               `json:"uploaded"` // successful asset uploads so far
	Releases    []*Release        `json:"releases"`
	Faults      Faults            `json:"faults"`
}

type Call struct {
	Args    []string `json:"args"`
	Op      string   `json:"op"`
	Write   bool     `json:"write"`
	TokenOK bool     `json:"token_ok"`
	Account string   `json:"account,omitempty"` // the login the call ran as
	Exit    int      `json:"exit"`
}

var (
	stateDir = os.Getenv("FAKEGH_STATE")
	remote   = os.Getenv("FAKEGH_REMOTE")
	realGit  = os.Getenv("FAKEGH_GIT")
	st       State
	call     Call
	stdout   bytes.Buffer
	stderr   bytes.Buffer
)

// exit is how a handler ends the call: the code, after stdout and stderr
// have been written.
type exit int

func main() {
	call.Args = os.Args[1:]
	code := run()
	os.Stdout.Write(stdout.Bytes())
	os.Stderr.Write(stderr.Bytes())
	call.Exit = code
	logCall()
	os.Exit(code)
}

func run() (code int) {
	defer func() {
		if v := recover(); v != nil {
			if e, ok := v.(exit); ok {
				code = int(e)
				return
			}
			panic(v)
		}
	}()
	if stateDir == "" || remote == "" || realGit == "" {
		fmt.Fprintln(&stderr, "fakegh: FAKEGH_STATE, FAKEGH_REMOTE and FAKEGH_GIT must be set by the wrapper")
		return 1
	}
	load()
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(&stderr, "Work seamlessly with GitHub from the command line.")
		return 0
	}
	switch args[0] {
	case "--version", "version":
		call.Op = "version"
		fmt.Fprintln(&stdout, "gh version 2.106.1 (2026-12-03)\nhttps://github.com/cli/cli/releases/tag/v2.106.1")
		return 0
	case "auth":
		if len(args) > 1 && args[1] == "status" {
			if len(args) > 2 {
				return unsupported() // --json, --show-token, --active … are not copied
			}
			call.Op = "auth status"
			auth()
			source := "GH_TOKEN"
			if os.Getenv("GH_TOKEN") == "" {
				source = "GITHUB_TOKEN"
			}
			envToken := os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != ""
			fmt.Fprintln(&stdout, "github.com")
			if envToken {
				fmt.Fprintf(&stdout, "  ✓ Logged in to github.com account %s (%s)\n  - Active account: true\n  - Git operations protocol: https\n  - Token: ghp_************************************\n", call.Account, source)
			}
			for i, login := range st.Keyring {
				fmt.Fprintf(&stdout, "\n  ✓ Logged in to github.com account %s (keyring)\n  - Active account: %v\n  - Git operations protocol: https\n  - Token: gho_************************************\n", login, !envToken && i == 0)
			}
			return 0
		}
	case "release":
		if len(args) > 1 {
			return release(args[1], args[2:])
		}
	case "api":
		return api(args[1:])
	}
	return unsupported()
}

func unsupported() int {
	call.Op = "unsupported"
	fmt.Fprintf(&stderr, "fakegh: unsupported: gh %s\n", strings.Join(os.Args[1:], " "))
	return 1
}

func fail(code int, format string, a ...any) {
	fmt.Fprintf(&stderr, format+"\n", a...)
	panic(exit(code))
}

func load() {
	data, err := os.ReadFile(filepath.Join(stateDir, "state.json"))
	if err != nil {
		fail(1, "fakegh: reading the state: %v", err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		fail(1, "fakegh: the state is not JSON: %v", err)
	}
}

func save() {
	data, err := json.MarshalIndent(&st, "", "  ")
	if err != nil {
		fail(1, "fakegh: %v", err)
	}
	tmp := filepath.Join(stateDir, ".state.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		fail(1, "fakegh: %v", err)
	}
	if err := os.Rename(tmp, filepath.Join(stateDir, "state.json")); err != nil {
		fail(1, "fakegh: %v", err)
	}
}

func logCall() {
	if stateDir == "" {
		return
	}
	line, _ := json.Marshal(&call)
	f, err := os.OpenFile(filepath.Join(stateDir, "calls.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// auth checks the token as gh would see it.
func auth() {
	tok := os.Getenv("GH_TOKEN")
	if tok == "" {
		tok = os.Getenv("GITHUB_TOKEN")
	}
	if tok == "" && st.StoredLogin {
		call.Account = st.StoredName
		return
	}
	if tok == "" {
		fail(4, "To get started with GitHub CLI, please run:  gh auth login\nAlternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token.")
	}
	h := sha256.Sum256([]byte(tok))
	sum := hex.EncodeToString(h[:])
	if login, ok := st.OtherTokens[sum]; ok {
		call.Account = login
		return
	}
	if sum != st.TokenSHA {
		fail(1, "gh: Bad credentials (HTTP 401)")
	}
	call.TokenOK, call.Account = true, st.Login
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// flags is a parsed command line: options by name (all values in order)
// and the positional arguments. Boolean options take no separate value;
// their value is "true" unless written --name=value.
type flags struct {
	opts map[string][]string
	pos  []string
}

func (f flags) has(name string) bool { _, ok := f.opts[name]; return ok }
func (f flags) get(name string) string {
	v := f.opts[name]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// boolOpt is a boolean option's value: set (given at all) and its value.
func (f flags) boolOpt(name string) (bool, bool) {
	if !f.has(name) {
		return false, false
	}
	v := f.get(name)
	b, err := strconv.ParseBool(v)
	if err != nil {
		fail(1, "invalid argument %q for \"--%s\" flag: strconv.ParseBool: parsing %q: invalid syntax", v, name, v)
	}
	return b, true
}

// parse reads args with the given options: short → long, and which longs
// are booleans; everything else known takes a value.
func parse(args []string, short map[string]string, boolean map[string]bool, known map[string]bool) flags {
	f := flags{opts: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.pos = append(f.pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			f.pos = append(f.pos, a)
			continue
		}
		var name, val string
		hasVal := false
		if strings.HasPrefix(a, "--") {
			name, val, hasVal = strings.Cut(a[2:], "=")
		} else {
			s := a[1:2]
			long, ok := short[s]
			if !ok {
				fail(1, "unknown shorthand flag: '%s' in %s", s, a)
			}
			name = long
			if len(a) > 2 {
				val, hasVal = strings.TrimPrefix(a[2:], "="), true
			}
		}
		if name == "repo" || name == "help" {
			// inherited
		} else if !known[name] && !boolean[name] {
			fail(1, "unknown flag: --%s", name)
		}
		switch {
		case boolean[name] || name == "help":
			if !hasVal {
				val = "true"
			}
		case !hasVal:
			if i+1 >= len(args) {
				fail(1, "flag needs an argument: --%s", name)
			}
			i++
			val = args[i]
		}
		f.opts[name] = append(f.opts[name], val)
	}
	return f
}

// repoFrom checks -R against the one repository the fake knows.
func repoFrom(f flags) {
	r := f.get("repo")
	if r == "" {
		r = os.Getenv("GH_REPO")
	}
	if r == "" {
		fail(1, "none of the git remotes configured for this repository point to a known GitHub host. To tell gh about a new GitHub host, please use `gh auth login`")
	}
	r = strings.TrimPrefix(r, "github.com/")
	if r != st.Repo {
		fail(1, "release not found")
	}
}

var releaseShort = map[string]string{"R": "repo", "d": "draft", "n": "notes", "F": "notes-file", "p": "prerelease", "t": "title", "y": "yes", "q": "jq", "w": "web", "L": "limit", "O": "order"}

func release(sub string, args []string) int {
	switch sub {
	case "create", "new":
		call.Op, call.Write = "create", true
		f := parse(args, releaseShort,
			map[string]bool{"draft": true, "latest": true, "verify-tag": true, "generate-notes": true, "prerelease": true, "notes-from-tag": true, "fail-on-no-commits": true},
			map[string]bool{"target": true, "title": true, "notes": true, "notes-file": true, "notes-start-tag": true, "discussion-category": true})
		return create(f)
	case "upload":
		call.Op, call.Write = "upload", true
		f := parse(args, releaseShort, map[string]bool{"clobber": true}, nil)
		return upload(f)
	case "edit":
		call.Op, call.Write = "edit", true
		f := parse(args, releaseShort,
			map[string]bool{"draft": true, "latest": true, "verify-tag": true, "prerelease": true},
			map[string]bool{"target": true, "title": true, "notes": true, "notes-file": true, "tag": true, "discussion-category": true})
		return edit(f)
	case "delete":
		call.Op, call.Write = "delete", true
		f := parse(args, releaseShort, map[string]bool{"yes": true, "cleanup-tag": true}, nil)
		return del(f)
	case "delete-asset":
		call.Op, call.Write = "delete-asset", true
		f := parse(args, releaseShort, map[string]bool{"yes": true}, nil)
		return delAsset(f)
	case "view":
		call.Op = "view"
		f := parse(args, releaseShort, map[string]bool{"web": true}, map[string]bool{"json": true, "jq": true, "template": true})
		return view(f)
	case "list", "ls":
		call.Op = "list"
		f := parse(args, releaseShort, map[string]bool{"exclude-drafts": true, "exclude-pre-releases": true}, map[string]bool{"json": true, "jq": true, "template": true, "limit": true, "order": true})
		return list(f)
	}
	return unsupported()
}

// readGate fails a read while reads_fail_after_publish holds.
func readGate() {
	if st.Faults.ReadsFailAfterPublish == "" || !st.Faults.PublishTried {
		return
	}
	if st.Faults.ReadsFailAfterPublish == "reset" {
		fail(1, "Get \"https://api.github.com/repos/%s/releases\": read tcp 192.0.2.10:52046->140.82.112.6:443: read: connection reset by peer", st.Repo)
	}
	apiError(502, "Bad Gateway", "https://docs.github.com/rest")
}

// publishTried records that a call that would make a release public was
// made (for reads_fail_after_publish).
func publishTried() {
	if st.Faults.ReadsFailAfterPublish != "" && !st.Faults.PublishTried {
		st.Faults.PublishTried = true
		save()
	}
}

func notReadable(f flags) {
	if f.has("jq") || f.has("template") {
		call.Op = "unsupported"
		fail(1, "fakegh: unsupported: --jq and --template are not copied by this stand-in; read the --json output")
	}
}

func git(args ...string) (string, error) {
	cmd := exec.Command(realGit, append([]string{"--git-dir", remote}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + stateDir}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// tagCommit is the commit the tag names in the remote, "" when there is
// no such tag.
func tagCommit(tag string) string {
	c, err := git("rev-parse", "-q", "--verify", "refs/tags/"+tag+"^{commit}")
	if err != nil {
		return ""
	}
	return c
}

func tagObject(tag string) (sha, typ string) {
	sha, err := git("rev-parse", "-q", "--verify", "refs/tags/"+tag)
	if err != nil {
		return "", ""
	}
	typ, _ = git("cat-file", "-t", sha)
	return sha, typ
}

// publish makes a draft public: the tag is created at the target when it
// is not there yet; it becomes the latest unless latest is false.
func publish(r *Release, latest bool) {
	publishTried()
	advanceMain()
	if tagCommit(r.Tag) == "" {
		target := r.Target
		if target == "" {
			target = "main"
		}
		if shortSHA(target) {
			// GitHub takes a branch name or a full commit SHA (gh: "Target
			// branch or full commit SHA").
			apiError(422, "Validation Failed", "https://docs.github.com/rest/releases/releases#update-a-release")
		}
		c, err := git("rev-parse", "-q", "--verify", target+"^{commit}")
		if err != nil || c == "" {
			apiError(422, "Validation Failed", "https://docs.github.com/rest/releases/releases#update-a-release")
		}
		if _, err := git("update-ref", "refs/tags/"+r.Tag, c); err != nil {
			fail(1, "fakegh: creating the tag in the remote: %v", err)
		}
	}
	r.Draft = false
	r.Published = now()
	markLatest(r, latest)
	if mode := st.Faults.LosePublishReply; mode != "" {
		// The release is public; the reply is lost on the way back.
		st.Faults.LosePublishReply = ""
		save()
		if mode == "reset" {
			fail(1, "Patch \"https://api.github.com/repos/%s/releases/%d\": read tcp 192.0.2.10:52044->140.82.112.6:443: read: connection reset by peer", st.Repo, r.ID)
		}
		apiError(502, "Bad Gateway", "https://docs.github.com/rest")
	}
}

// shortSHA says whether s looks like an abbreviated commit SHA.
func shortSHA(s string) bool {
	if len(s) >= 40 || len(s) < 4 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func newID() int64 {
	if st.NextID == 0 {
		st.NextID = 1000
	}
	st.NextID++
	return st.NextID
}

func htmlURL(r *Release) string {
	if r.Draft {
		return "https://github.com/" + st.Repo + "/releases/tag/" + r.Untagged
	}
	return "https://github.com/" + st.Repo + "/releases/tag/" + r.Tag
}

// find is the release gh's FetchRelease finds by tag name: the published
// one, else the first draft carrying that name.
func find(tag string) *Release {
	for _, r := range st.Releases {
		if r.Tag == tag && !r.Draft {
			return r
		}
	}
	for _, r := range st.Releases {
		if r.Tag == tag && r.Draft {
			return r
		}
	}
	return nil
}

func notes(f flags) (string, bool) {
	switch {
	case f.has("notes-file"):
		p := f.get("notes-file")
		var data []byte
		var err error
		if p == "-" {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(p)
		}
		if err != nil {
			fail(1, "%v", err)
		}
		return string(data), true
	case f.has("notes"):
		return f.get("notes"), true
	}
	return "", false
}

func create(f flags) int {
	notReadable(f)
	auth()
	repoFrom(f)
	if len(f.pos) == 0 {
		fail(1, "tag required when not running interactively")
	}
	tag, files := f.pos[0], f.pos[1:]
	draft, _ := f.boolOpt("draft")
	if v, _ := f.boolOpt("verify-tag"); v && tagCommit(tag) == "" {
		fail(1, "tag %s doesn't exist in the repo %s, aborting due to --verify-tag flag", tag, st.Repo)
	}
	if len(files) > 0 && !draft {
		for _, r := range st.Releases {
			if r.Tag == tag && !r.Draft {
				fail(1, "a release with the same tag name already exists: %s", tag)
			}
		}
	}
	body, _ := notes(f)
	if gen, _ := f.boolOpt("generate-notes"); gen {
		body += "\n## What's Changed\n* first release by @" + "octo-contributor in https://github.com/" + st.Repo + "/pull/1\n"
	}
	r := &Release{ID: newID(), Tag: tag, Target: f.get("target"), Name: f.get("title"), Body: body, Draft: true, Created: now()}
	r.Prerelease, _ = f.boolOpt("prerelease")
	r.Untagged = fmt.Sprintf("untagged-%x", sha256.Sum256([]byte(fmt.Sprint(r.ID))))[:29]
	if r.Name == "" {
		r.Name = tag
	}
	st.Releases = append(st.Releases, r)
	save()
	for _, p := range files {
		if err := putAsset(r, p); err != nil {
			if !draft {
				removeRelease(r)
				save()
			}
			fail(1, "%v", err)
		}
	}
	if !draft {
		l, set := f.boolOpt("latest")
		publish(r, l || !set)
	}
	save()
	fmt.Fprintln(&stdout, htmlURL(r))
	return 0
}

func markLatest(r *Release, latest bool) {
	if latest {
		for _, o := range st.Releases {
			o.Latest = false
		}
	}
	r.Latest = latest && !r.Draft && !r.Prerelease
}

// advanceMain fires the advance_main fault: a new commit, holding the same
// tree, on top of the remote's main.
func advanceMain() {
	if !st.Faults.AdvanceMain {
		return
	}
	head, err := git("rev-parse", "refs/heads/main")
	if err != nil {
		fail(1, "fakegh: advance_main: %v", err)
	}
	cmd := exec.Command(realGit, "--git-dir", remote, "commit-tree", head+"^{tree}", "-p", head, "-m", "pushed by another session meanwhile")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + stateDir,
		"GIT_AUTHOR_NAME=other", "GIT_AUTHOR_EMAIL=other@example.invalid", "GIT_COMMITTER_NAME=other", "GIT_COMMITTER_EMAIL=other@example.invalid"}
	out, err := cmd.Output()
	if err != nil {
		fail(1, "fakegh: advance_main: %v", err)
	}
	if _, err := git("update-ref", "refs/heads/main", strings.TrimSpace(string(out))); err != nil {
		fail(1, "fakegh: advance_main: %v", err)
	}
}

func removeRelease(r *Release) {
	for i, o := range st.Releases {
		if o == r {
			st.Releases = append(st.Releases[:i], st.Releases[i+1:]...)
			return
		}
	}
}

// putAsset uploads one file, faults included; the state is saved after
// each upload, as each is a request of its own on GitHub.
func putAsset(r *Release, p string) error {
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	name := filepath.Base(strings.SplitN(p, "#", 2)[0])
	a := &Asset{ID: newID(), Name: name, ContentType: "application/octet-stream", Created: now()}
	if n := st.Faults.FailUploadAfter; n != nil && st.Uploaded >= *n {
		st.Faults.FailUploadAfter = nil
		a.State = "starter"
		r.Assets = append(r.Assets, a)
		save()
		return errors.New("HTTP 502: Bad Gateway (https://uploads.github.com/repos/" + st.Repo + "/releases/" + fmt.Sprint(r.ID) + "/assets?label=&name=" + url.QueryEscape(name) + ")")
	}
	for i, c := range st.Faults.Corrupt {
		if c == name && len(data) > 0 {
			data = bytes.Clone(data)
			data[len(data)-1] ^= 0xff
			st.Faults.Corrupt = append(st.Faults.Corrupt[:i], st.Faults.Corrupt[i+1:]...)
			break
		}
	}
	a.Data = filepath.Join("assets", fmt.Sprint(a.ID))
	if err := os.MkdirAll(filepath.Join(stateDir, "assets"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stateDir, a.Data), data, 0o644); err != nil {
		return err
	}
	h := sha256.Sum256(data)
	a.Size, a.Digest, a.State = int64(len(data)), "sha256:"+hex.EncodeToString(h[:]), "uploaded"
	for i, n := range st.Faults.NullDigest {
		if n == name {
			a.Digest = ""
			st.Faults.NullDigest = append(st.Faults.NullDigest[:i], st.Faults.NullDigest[i+1:]...)
			break
		}
	}
	r.Assets = append(r.Assets, a)
	st.Uploaded++
	save()
	return nil
}

func upload(f flags) int {
	auth()
	repoFrom(f)
	if len(f.pos) < 2 {
		fail(1, "accepts at least 2 arg(s), received %d", len(f.pos))
	}
	r := find(f.pos[0])
	if r == nil {
		fail(1, "release not found")
	}
	clobber, _ := f.boolOpt("clobber")
	var existing []string
	for _, p := range f.pos[1:] {
		name := filepath.Base(strings.SplitN(p, "#", 2)[0])
		for _, a := range r.Assets {
			if a.Name == name {
				existing = append(existing, name)
			}
		}
	}
	if len(existing) > 0 && !clobber {
		fail(1, "asset under the same name already exists: [%s]", strings.Join(existing, " "))
	}
	for _, p := range f.pos[1:] {
		name := filepath.Base(strings.SplitN(p, "#", 2)[0])
		if clobber {
			kept := r.Assets[:0]
			for _, a := range r.Assets {
				if a.Name != name {
					kept = append(kept, a)
				}
			}
			r.Assets = kept
			save()
		}
		if err := putAsset(r, p); err != nil {
			fail(1, "%v", err)
		}
	}
	return 0
}

func edit(f flags) int {
	auth()
	repoFrom(f)
	if len(f.pos) != 1 {
		fail(1, "accepts 1 arg(s), received %d", len(f.pos))
	}
	r := find(f.pos[0])
	if r == nil {
		fail(1, "release not found")
	}
	if len(f.opts) == 0 || (len(f.opts) == 1 && f.has("repo")) {
		fail(1, "use flags to specify properties to edit")
	}
	if d, set := f.boolOpt("draft"); set && !d && r.Draft {
		refusedBeforeEffect()
	}
	if v, _ := f.boolOpt("verify-tag"); v && f.get("tag") != "" && tagCommit(f.get("tag")) == "" {
		fail(1, "tag %s doesn't exist in the repo %s, aborting due to --verify-tag flag", f.get("tag"), st.Repo)
	}
	if f.has("tag") {
		r.Tag = f.get("tag")
	}
	if f.has("target") {
		r.Target = f.get("target")
	}
	if f.has("title") {
		r.Name = f.get("title")
	}
	if b, ok := notes(f); ok {
		r.Body = b
	}
	if p, set := f.boolOpt("prerelease"); set {
		r.Prerelease = p
	}
	l, lset := f.boolOpt("latest")
	if d, set := f.boolOpt("draft"); set {
		if !d && r.Draft {
			publish(r, l || !lset)
		} else if d {
			r.Draft, r.Latest = true, false
		}
	}
	if lset {
		if r.Draft && l {
			apiError(422, "Validation Failed", "https://docs.github.com/rest/releases/releases#update-a-release")
		}
		markLatest(r, l)
	}
	save()
	fmt.Fprintln(&stdout, htmlURL(r))
	return 0
}

func del(f flags) int {
	auth()
	repoFrom(f)
	if len(f.pos) != 1 {
		fail(1, "accepts 1 arg(s), received %d", len(f.pos))
	}
	r := find(f.pos[0])
	if r == nil {
		fail(1, "release not found")
	}
	removeRelease(r)
	if c, _ := f.boolOpt("cleanup-tag"); c {
		if _, err := git("update-ref", "-d", "refs/tags/"+r.Tag); err != nil {
			fail(1, "fakegh: deleting the tag: %v", err)
		}
	}
	save()
	return 0
}

func delAsset(f flags) int {
	auth()
	repoFrom(f)
	if len(f.pos) != 2 {
		fail(1, "accepts 2 arg(s), received %d", len(f.pos))
	}
	r := find(f.pos[0])
	if r == nil {
		fail(1, "release not found")
	}
	for i, a := range r.Assets {
		if a.Name == f.pos[1] {
			r.Assets = append(r.Assets[:i], r.Assets[i+1:]...)
			save()
			return 0
		}
	}
	fail(1, "asset %s not found in release %s", f.pos[1], r.Tag)
	return 1
}

// viewAsset is an asset as gh release view --json prints it.
func viewAsset(r *Release, a *Asset) map[string]any {
	var digest any
	if a.Digest != "" {
		digest = a.Digest
	}
	return map[string]any{
		"apiUrl":        "https://api.github.com/repos/" + st.Repo + "/releases/assets/" + fmt.Sprint(a.ID),
		"contentType":   a.ContentType,
		"createdAt":     a.Created,
		"digest":        digest,
		"downloadCount": 0,
		"id":            fmt.Sprintf("RA_kw%d", a.ID),
		"label":         "",
		"name":          a.Name,
		"size":          a.Size,
		"state":         a.State,
		"updatedAt":     a.Created,
		"url":           "https://github.com/" + st.Repo + "/releases/download/" + r.Tag + "/" + a.Name,
	}
}

func viewFields(r *Release) map[string]any {
	assets := []any{}
	for _, a := range r.Assets {
		assets = append(assets, viewAsset(r, a))
	}
	var published any
	if r.Published != "" {
		published = r.Published
	}
	return map[string]any{
		"apiUrl":          "https://api.github.com/repos/" + st.Repo + "/releases/" + fmt.Sprint(r.ID),
		"assets":          assets,
		"author":          map[string]any{"id": "MDQ6VXNlcjE=", "login": "machine-account"},
		"body":            r.Body,
		"createdAt":       r.Created,
		"databaseId":      r.ID,
		"id":              fmt.Sprintf("RE_kw%d", r.ID),
		"isDraft":         r.Draft,
		"isImmutable":     false,
		"isPrerelease":    r.Prerelease,
		"name":            r.Name,
		"publishedAt":     published,
		"tagName":         r.Tag,
		"tarballUrl":      "https://api.github.com/repos/" + st.Repo + "/tarball/" + r.Tag,
		"targetCommitish": r.Target,
		"uploadUrl":       "https://uploads.github.com/repos/" + st.Repo + "/releases/" + fmt.Sprint(r.ID) + "/assets{?name,label}",
		"url":             htmlURL(r),
		"zipballUrl":      "https://api.github.com/repos/" + st.Repo + "/zipball/" + r.Tag,
	}
}

// pick prints the fields asked for, keys sorted (json.Marshal sorts map
// keys), one line.
func pick(all map[string]any, fields string) map[string]any {
	out := map[string]any{}
	for _, k := range strings.Split(fields, ",") {
		k = strings.TrimSpace(k)
		v, ok := all[k]
		if !ok {
			var names []string
			for n := range all {
				names = append(names, n)
			}
			sort.Strings(names)
			fail(1, "Unknown JSON field: %q\nAvailable fields:\n  %s", k, strings.Join(names, "\n  "))
		}
		out[k] = v
	}
	return out
}

func printLine(v any) {
	data, _ := json.Marshal(v)
	stdout.Write(append(data, '\n'))
}

func latest() *Release {
	for _, r := range st.Releases {
		if r.Latest && !r.Draft {
			return r
		}
	}
	return nil
}

func view(f flags) int {
	notReadable(f)
	auth()
	repoFrom(f)
	readGate()
	var r *Release
	if len(f.pos) > 0 {
		r = find(f.pos[0])
	} else {
		r = latest()
	}
	if r == nil {
		fail(1, "release not found")
	}
	if f.has("json") {
		printLine(pick(viewFields(r), f.get("json")))
		return 0
	}
	fmt.Fprintf(&stdout, "title:\t%s\ntag:\t%s\ndraft:\t%v\nprerelease:\t%v\nimmutable:\tfalse\nauthor:\tmachine-account\ncreated:\t%s\n", r.Name, r.Tag, r.Draft, r.Prerelease, r.Created)
	if !r.Draft {
		fmt.Fprintf(&stdout, "published:\t%s\n", r.Published)
	}
	fmt.Fprintf(&stdout, "url:\t%s\n", htmlURL(r))
	for _, a := range r.Assets {
		fmt.Fprintf(&stdout, "asset:\t%s\n", a.Name)
	}
	fmt.Fprintf(&stdout, "--\n%s", r.Body)
	if !strings.HasSuffix(r.Body, "\n") {
		fmt.Fprintln(&stdout)
	}
	return 0
}

func list(f flags) int {
	notReadable(f)
	auth()
	repoFrom(f)
	readGate()
	exclude, _ := f.boolOpt("exclude-drafts")
	var rows []map[string]any
	rels := append([]*Release(nil), st.Releases...)
	sort.SliceStable(rels, func(i, j int) bool { return rels[i].Created > rels[j].Created })
	l := latest()
	for _, r := range rels {
		if exclude && r.Draft {
			continue
		}
		var published any
		if r.Published != "" {
			published = r.Published
		}
		rows = append(rows, map[string]any{"createdAt": r.Created, "isDraft": r.Draft, "isImmutable": false, "isLatest": r == l,
			"isPrerelease": r.Prerelease, "name": r.Name, "publishedAt": published, "tagName": r.Tag})
	}
	if f.has("json") {
		out := []any{}
		for _, row := range rows {
			out = append(out, pick(row, f.get("json")))
		}
		printLine(out)
		return 0
	}
	for _, row := range rows {
		badge := ""
		switch {
		case row["isLatest"] == true:
			badge = "Latest"
		case row["isDraft"] == true:
			badge = "Draft"
		}
		when := row["publishedAt"]
		if when == nil {
			when = row["createdAt"]
		}
		fmt.Fprintf(&stdout, "%s\t%s\t%s\t%v\n", row["name"], badge, row["tagName"], when)
	}
	return 0
}

// --- gh api ---

func apiError(status int, message, doc string) {
	body, _ := json.Marshal(map[string]string{"message": message, "documentation_url": doc, "status": fmt.Sprint(status)})
	stdout.Write(body)
	fail(1, "gh: %s (HTTP %d)", message, status)
}

func restAsset(r *Release, a *Asset) map[string]any {
	var digest any
	if a.Digest != "" {
		digest = a.Digest
	}
	return map[string]any{
		"url": "https://api.github.com/repos/" + st.Repo + "/releases/assets/" + fmt.Sprint(a.ID), "id": a.ID,
		"node_id": fmt.Sprintf("RA_kw%d", a.ID), "name": a.Name, "label": nil, "content_type": a.ContentType,
		"state": a.State, "size": a.Size, "digest": digest, "download_count": 0, "created_at": a.Created,
		"updated_at": a.Created, "browser_download_url": "https://github.com/" + st.Repo + "/releases/download/" + r.Tag + "/" + a.Name,
	}
}

func restRelease(r *Release) map[string]any {
	assets := []any{}
	for _, a := range r.Assets {
		assets = append(assets, restAsset(r, a))
	}
	var published any
	if r.Published != "" {
		published = r.Published
	}
	base := "https://api.github.com/repos/" + st.Repo + "/releases/" + fmt.Sprint(r.ID)
	return map[string]any{
		"url": base, "assets_url": base + "/assets", "upload_url": "https://uploads.github.com/repos/" + st.Repo + "/releases/" + fmt.Sprint(r.ID) + "/assets{?name,label}",
		"html_url": htmlURL(r), "id": r.ID, "node_id": fmt.Sprintf("RE_kw%d", r.ID), "tag_name": r.Tag,
		"target_commitish": r.Target, "name": r.Name, "draft": r.Draft, "immutable": false, "prerelease": r.Prerelease,
		"created_at": r.Created, "published_at": published, "assets": assets, "body": r.Body,
		"tarball_url": "https://api.github.com/repos/" + st.Repo + "/tarball/" + r.Tag,
		"zipball_url": "https://api.github.com/repos/" + st.Repo + "/zipball/" + r.Tag,
	}
}

func printBody(v any) {
	data, _ := json.Marshal(v)
	stdout.Write(data)
}

func byID(s string) *Release {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	for _, r := range st.Releases {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func api(args []string) int {
	call.Op = "api"
	f := parse(args, map[string]string{"X": "method", "f": "raw-field", "F": "field", "H": "header", "i": "include", "q": "jq", "t": "template", "p": "preview"},
		map[string]bool{"paginate": true, "silent": true, "include": true, "slurp": true, "verbose": true},
		map[string]bool{"method": true, "raw-field": true, "field": true, "header": true, "jq": true, "template": true, "input": true, "hostname": true, "cache": true, "preview": true})
	notReadable(f)
	if len(f.pos) != 1 {
		fail(1, "accepts 1 arg(s), received %d", len(f.pos))
	}
	if f.has("input") {
		return unsupported()
	}
	params := map[string]any{}
	for _, kv := range f.opts["raw-field"] {
		k, v, _ := strings.Cut(kv, "=")
		params[k] = v
	}
	for _, kv := range f.opts["field"] {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case v == "true":
			params[k] = true
		case v == "false":
			params[k] = false
		case v == "null":
			params[k] = nil
		default:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				params[k] = n
			} else {
				params[k] = v
			}
		}
	}
	method := strings.ToUpper(f.get("method"))
	if method == "" {
		method = "GET"
		if len(params) > 0 {
			method = "POST"
		}
	}
	call.Write = method != "GET"
	call.Op = "api " + method
	auth()
	if method == "GET" && strings.Trim(f.pos[0], "/") != "user" {
		readGate()
	}
	if strings.Trim(f.pos[0], "/") == "graphql" {
		call.Write = false
		return unsupported()
	}
	endpoint := strings.TrimPrefix(f.pos[0], "/")
	endpoint = strings.TrimPrefix(endpoint, "https://api.github.com/")
	if strings.Contains(endpoint, "{owner}") || strings.Contains(endpoint, "{repo}") {
		r := os.Getenv("GH_REPO")
		if r == "" {
			fail(1, "none of the git remotes configured for this repository point to a known GitHub host. To tell gh about a new GitHub host, please use `gh auth login`")
		}
		o, n, _ := strings.Cut(strings.TrimPrefix(r, "github.com/"), "/")
		endpoint = strings.ReplaceAll(strings.ReplaceAll(endpoint, "{owner}", o), "{repo}", n)
	}
	path, _, _ := strings.Cut(endpoint, "?")
	if strings.TrimSuffix(path, "/") == "user" {
		if method != "GET" {
			return unsupported()
		}
		call.Op = "api user"
		printBody(map[string]any{"login": call.Account, "id": 1000001, "node_id": "U_kw", "type": "User", "site_admin": false})
		return 0
	}
	prefix := "repos/" + st.Repo + "/"
	if !strings.HasPrefix(path, prefix) {
		apiError(404, "Not Found", "https://docs.github.com/rest")
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/"), "/")
	notFound := func() { apiError(404, "Not Found", "https://docs.github.com/rest/releases/releases") }
	switch {
	case method == "GET" && len(parts) == 1 && parts[0] == "releases":
		out := []any{}
		for i := len(st.Releases) - 1; i >= 0; i-- {
			out = append(out, restRelease(st.Releases[i]))
		}
		printBody(out)
	case method == "POST" && len(parts) == 1 && parts[0] == "releases":
		call.Op = "api create"
		return apiCreate(params)
	case method == "GET" && len(parts) == 2 && parts[0] == "releases" && parts[1] == "latest":
		r := latest()
		if r == nil {
			notFound()
		}
		printBody(restRelease(r))
	case method == "GET" && len(parts) == 3 && parts[0] == "releases" && parts[1] == "tags":
		for _, r := range st.Releases {
			if r.Tag == parts[2] && !r.Draft {
				printBody(restRelease(r))
				return 0
			}
		}
		notFound()
	case len(parts) == 3 && parts[0] == "releases" && parts[1] == "assets":
		for _, r := range st.Releases {
			for i, a := range r.Assets {
				if fmt.Sprint(a.ID) != parts[2] {
					continue
				}
				switch method {
				case "GET":
					printBody(restAsset(r, a))
					return 0
				case "DELETE":
					call.Op = "api delete-asset"
					r.Assets = append(r.Assets[:i], r.Assets[i+1:]...)
					save()
					return 0
				}
				return unsupported()
			}
		}
		notFound()
	case len(parts) == 2 && parts[0] == "releases":
		r := byID(parts[1])
		if r == nil {
			notFound()
		}
		switch method {
		case "GET":
			printBody(restRelease(r))
		case "PATCH":
			call.Op = "api update"
			return apiUpdate(r, params)
		case "DELETE":
			call.Op = "api delete"
			removeRelease(r)
			save()
		default:
			return unsupported()
		}
	case method == "GET" && len(parts) == 3 && parts[0] == "releases" && parts[2] == "assets":
		r := byID(parts[1])
		if r == nil {
			notFound()
		}
		out := []any{}
		for _, a := range r.Assets {
			out = append(out, restAsset(r, a))
		}
		printBody(out)
	case method == "GET" && len(parts) == 4 && parts[0] == "git" && (parts[1] == "ref" || parts[1] == "refs") && parts[2] == "tags":
		sha, typ := tagObject(parts[3])
		if sha == "" {
			apiError(404, "Not Found", "https://docs.github.com/rest/git/refs#get-a-reference")
		}
		printBody(map[string]any{"ref": "refs/tags/" + parts[3], "node_id": "REF_kw", "url": "https://api.github.com/" + prefix + "git/refs/tags/" + parts[3],
			"object": map[string]any{"sha": sha, "type": typ, "url": "https://api.github.com/" + prefix + "git/" + typ + "s/" + sha}})
	default:
		return unsupported()
	}
	return 0
}

func boolParam(params map[string]any, k string) (bool, bool) {
	v, ok := params[k]
	if !ok {
		return false, false
	}
	b, isBool := v.(bool)
	if !isBool {
		apiError(422, fmt.Sprintf("Invalid request.\n\nFor 'properties/%s', %q is not a boolean.", k, fmt.Sprint(v)), "https://docs.github.com/rest/releases/releases")
	}
	return b, true
}

func strParam(params map[string]any, k string) (string, bool) {
	v, ok := params[k]
	if !ok {
		return "", false
	}
	return fmt.Sprint(v), true
}

func apiCreate(params map[string]any) int {
	tag, _ := strParam(params, "tag_name")
	if tag == "" {
		apiError(422, "Validation Failed", "https://docs.github.com/rest/releases/releases#create-a-release")
	}
	r := &Release{ID: newID(), Tag: tag, Draft: false, Created: now()}
	r.Target, _ = strParam(params, "target_commitish")
	r.Name, _ = strParam(params, "name")
	r.Body, _ = strParam(params, "body")
	if g, _ := boolParam(params, "generate_release_notes"); g {
		r.Body += "\n## What's Changed\n* first release by @" + "octo-contributor in https://github.com/" + st.Repo + "/pull/1\n"
	}
	d, _ := boolParam(params, "draft")
	r.Prerelease, _ = boolParam(params, "prerelease")
	r.Untagged = fmt.Sprintf("untagged-%x", sha256.Sum256([]byte(fmt.Sprint(r.ID))))[:29]
	r.Draft = true
	st.Releases = append(st.Releases, r)
	if !d {
		l, _ := strParam(params, "make_latest")
		publish(r, l != "false")
	}
	save()
	printBody(restRelease(r))
	return 0
}

// refusedBeforeEffect fires the lose_publish_reply "refused" fault: the
// call that would make a release public fails before it changes anything.
// It runs at the start of every such call, so it also records that one was
// made.
func refusedBeforeEffect() {
	publishTried()
	if st.Faults.LosePublishReply != "refused" {
		return
	}
	st.Faults.LosePublishReply = ""
	save()
	apiError(502, "Bad Gateway", "https://docs.github.com/rest")
}

func apiUpdate(r *Release, params map[string]any) int {
	if d, ok := params["draft"].(bool); ok && !d && r.Draft {
		refusedBeforeEffect()
	}
	if v, ok := strParam(params, "tag_name"); ok {
		r.Tag = v
	} else if r.Draft {
		// GitHub drops a draft's pending tag when an update does not name
		// it: the draft is left on its untagged-… placeholder, and is
		// published under it (gh's own edit.go: "If we don't provide any tag
		// name, the API will remove the current tag from the release"; the
		// gh maintainers confirmed it as GitHub's behaviour, cli/cli#5422).
		r.Tag = r.Untagged
	}
	if v, ok := strParam(params, "target_commitish"); ok {
		r.Target = v
	}
	if v, ok := strParam(params, "name"); ok {
		r.Name = v
	}
	if v, ok := strParam(params, "body"); ok {
		r.Body = v
	}
	if p, ok := boolParam(params, "prerelease"); ok {
		r.Prerelease = p
	}
	ml, mlSet := strParam(params, "make_latest")
	if d, ok := boolParam(params, "draft"); ok {
		if !d && r.Draft {
			publish(r, ml != "false")
		} else if d {
			r.Draft, r.Latest = true, false
		}
	}
	if l, ok := ml, mlSet; ok {
		if l == "true" && r.Draft {
			apiError(422, "Validation Failed", "https://docs.github.com/rest/releases/releases#update-a-release")
		}
		markLatest(r, l == "true")
	}
	save()
	printBody(restRelease(r))
	return 0
}
