//go:build unix

package main

// The harness's side of the fake GitHub (testdata/fakegh): its state file
// as the tests read and preset it, and its call log.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
)

type ghAsset struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Digest      string `json:"digest"`
	State       string `json:"state"`
	ContentType string `json:"content_type"`
	Created     string `json:"created"`
	Data        string `json:"data"`
}

type ghRelease struct {
	ID         int64      `json:"id"`
	Tag        string     `json:"tag"`
	Target     string     `json:"target"`
	Name       string     `json:"name"`
	Body       string     `json:"body"`
	Draft      bool       `json:"draft"`
	Prerelease bool       `json:"prerelease"`
	Latest     bool       `json:"latest"`
	Created    string     `json:"created"`
	Published  string     `json:"published"`
	Untagged   string     `json:"untagged"`
	Assets     []*ghAsset `json:"assets"`
	Author     string     `json:"author,omitempty"`
	Immutable  bool       `json:"immutable,omitempty"`
}

type ghFaults struct {
	FailUploadAfter       *int     `json:"fail_upload_after,omitempty"`
	Corrupt               []string `json:"corrupt,omitempty"`
	NullDigest            []string `json:"null_digest,omitempty"`
	AdvanceMain           bool     `json:"advance_main,omitempty"`
	LosePublishReply      string   `json:"lose_publish_reply,omitempty"`
	ReadsFailAfterPublish string   `json:"reads_fail_after_publish,omitempty"`
	PublishTried          bool     `json:"publish_tried,omitempty"`
}

type ghState struct {
	Repo        string            `json:"repo"`
	StoredLogin bool              `json:"stored_login"`
	TokenSHA    string            `json:"token_sha256"`
	Login       string            `json:"login"`
	OtherTokens map[string]string `json:"other_tokens"`
	StoredName  string            `json:"stored_name"`
	Keyring     []string          `json:"keyring"`
	NextID      int64             `json:"next_id"`
	Uploaded    int               `json:"uploaded"`
	Releases    []*ghRelease      `json:"releases"`
	Faults      ghFaults          `json:"faults"`
	// The rest mirrors testdata/fakegh's State field for field: the harness
	// reads the whole state and writes it back, so a field missing here
	// would be dropped (see actions_test.go for what each one stands for).
	RunTokenSHA       string            `json:"run_token_sha256,omitempty"`
	ImmutableReleases bool              `json:"immutable_releases,omitempty"`
	UsedImmutableTags []string          `json:"used_immutable_tags,omitempty"`
	Runs              []*ghRun          `json:"workflow_runs,omitempty"`
	CheckRuns         []*ghCheckRun     `json:"check_runs,omitempty"`
	Statuses          []*ghCommitStatus `json:"statuses,omitempty"`
}

type ghRun struct {
	ID           int64         `json:"id"`
	Path         string        `json:"path"`
	Name         string        `json:"name"`
	DisplayTitle string        `json:"display_title"`
	Event        string        `json:"event"`
	HeadSHA      string        `json:"head_sha"`
	HeadBranch   string        `json:"head_branch"`
	Actor        string        `json:"actor"`
	CheckSuiteID int64         `json:"check_suite_id"`
	Created      string        `json:"created"`
	Attempts     []*ghAttempt  `json:"attempts"`
	Artifacts    []*ghArtifact `json:"artifacts,omitempty"`
}

type ghAttempt struct {
	TriggeringActor string   `json:"triggering_actor"`
	Status          string   `json:"status"`
	Conclusion      string   `json:"conclusion"`
	Jobs            []*ghJob `json:"jobs"`
}

type ghJob struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

type ghArtifact struct {
	ID      int64             `json:"id"`
	Name    string            `json:"name"`
	Expired bool              `json:"expired"`
	Files   map[string]string `json:"files"`
}

type ghCheckRun struct {
	ID         int64  `json:"id"`
	SHA        string `json:"sha"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	App        string `json:"app"`
	SuiteID    int64  `json:"suite_id"`
}

type ghCommitStatus struct {
	SHA     string `json:"sha"`
	Context string `json:"context"`
	State   string `json:"state"`
}

type ghCall struct {
	Args     []string `json:"args"`
	Op       string   `json:"op"`
	Write    bool     `json:"write"`
	TokenOK  bool     `json:"token_ok"`
	Account  string   `json:"account,omitempty"`
	Exit     int      `json:"exit"`
	RunToken bool     `json:"run_token,omitempty"`
	// Params is the body of a gh api call that is not a GET as GitHub
	// gets it, from -f/-F or --input (the fake logs it): what was asked,
	// whichever way gh was told.
	Params map[string]any `json:"params,omitempty"`
}

func (w *world) ghStatePath() string { return filepath.Join(w.ghDir, "state.json") }

// initGitHub writes the empty state: the one repository; the world's
// token, which belongs to the studio's machine account; another valid
// token, w.otherToken, belonging to another account (his own, say); and a
// login gh has stored — as on the development machine, where it is his own
// account: a gh call without a token in the environment goes through as
// that account.
func (w *world) initGitHub() {
	w.t.Helper()
	w.saveGH(ghState{Repo: repoName, StoredLogin: true, StoredName: personalLogin, Keyring: []string{personalLogin, machineLogin},
		TokenSHA: sha([]byte(w.token)), Login: machineLogin,
		OtherTokens: map[string]string{sha([]byte(w.otherToken)): personalLogin}, NextID: 1000})
}

// machineLogin is the studio's machine account ([裁] 2026-12-16 17:04
// 「核令牌所属的登录名等于工作室机器号」): the constant of the tool's own record,
// since the login lives in one place only (intent 2026-12-18「登录名只住一处」).
// personalLogin stands for any other account a token may belong to (made up).
const (
	machineLogin  = github.MachineLogin
	personalLogin = "someone-personal"
)

func (w *world) gh() ghState {
	w.t.Helper()
	data, err := os.ReadFile(w.ghStatePath())
	if err != nil {
		w.t.Fatal(err)
	}
	var s ghState
	if err := json.Unmarshal(data, &s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) saveGH(s ghState) {
	w.t.Helper()
	data, err := json.MarshalIndent(&s, "", "  ")
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(w.ghStatePath(), string(data))
}

// calls is every gh call so far, in order.
func (w *world) calls() []ghCall {
	w.t.Helper()
	f, err := os.Open(filepath.Join(w.ghDir, "calls.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	defer f.Close()
	var out []ghCall
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var c ghCall
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			w.t.Fatalf("gh call log: %v", err)
		}
		out = append(out, c)
	}
	return out
}

func writes(cs []ghCall) []ghCall {
	return slices.DeleteFunc(slices.Clone(cs), func(c ghCall) bool { return !c.Write })
}

// noUnsupported: every gh call was one the stand-in knows — a call it
// refused as unknown would make the rest of the test meaningless.
func (w *world) noUnsupported(cs []ghCall) {
	w.t.Helper()
	for _, c := range cs {
		if c.Op == "unsupported" {
			w.t.Errorf("the tool ran gh %q, which the stand-in does not copy (see testdata/fakegh); ask the tester to extend it", c.Args)
		}
	}
}

// tokenOnEveryWrite: every write call gh received so far, in every run of
// this world, came with the token from the environment (the fake falls
// back to the stored login — his own account — otherwise); every run of
// the tool that wrote read the token's account before its first write
// ([裁] 2026-12-16 17:04「任何写调用之前」); no argument of gh or git holds the
// token in any recoverable form.
func (w *world) tokenOnEveryWrite() {
	w.t.Helper()
	cs := w.calls()
	for _, c := range writes(cs) {
		if !c.TokenOK {
			w.t.Errorf("gh did not get the token from the environment on %q (account %q)", c.Args, c.Account)
		}
	}
	for i, start := range w.runs {
		end := len(cs)
		if i+1 < len(w.runs) {
			end = w.runs[i+1]
		}
		if start > end {
			continue
		}
		if p := accountReadFirst(cs[start:end]); p != "" {
			w.t.Errorf("run %d of the tool: %s", i+1, p)
		}
	}
	w.noTokenInArgs()
}

// readsAccount says whether a call read the token's account.
func readsAccount(c ghCall) bool {
	return (c.Op == "api user" || c.Op == "auth status") && c.Exit == 0 && c.TokenOK
}

// accountReadFirst says what is wrong when calls (one run) write without
// a read of the token's account before the first write; "" when nothing.
func accountReadFirst(calls []ghCall) string {
	first := slices.IndexFunc(calls, func(c ghCall) bool { return c.Write })
	if first < 0 || slices.ContainsFunc(calls[:first], readsAccount) {
		return ""
	}
	return fmt.Sprintf("no read of the token's account (gh api user, gh auth status) before the first write %q ([裁] 2026-12-16 17:04)", calls[first].Args)
}

// holdsToken says whether s holds the token as it is or inside a base64
// run (as in an Authorization: Basic header), standard or URL alphabet.
func (w *world) holdsToken(s string) bool { return r2HoldsSecret(s, w.token) }

// r2HoldsSecret says whether s holds tok as it is or inside a base64 run,
// standard or URL alphabet — for the world's token and the run's alike.
func r2HoldsSecret(s, tok string) bool {
	if strings.Contains(s, tok) {
		return true
	}
	for _, run := range base64Runs.FindAllString(s, -1) {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if d, err := enc.DecodeString(strings.TrimRight(run, "=")); err == nil && strings.Contains(string(d), tok) {
				return true
			}
			if d, err := enc.DecodeString(run); err == nil && strings.Contains(string(d), tok) {
				return true
			}
		}
	}
	return false
}

var base64Runs = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}={0,2}`)

// noWrites: gh received no write call and no call the stand-in does not
// know (which might have been one).
func (w *world) noWrites() {
	w.t.Helper()
	cs := w.calls()
	if ws := writes(cs); len(ws) != 0 {
		w.t.Errorf("gh received write calls: %v", ws)
	}
	w.noUnsupported(cs)
}

// tokenInArgs says where the token was given as an argument of gh or git
// (intent 测什么「进程参数里看不到令牌」); toolGit is how many git calls the shim saw
// started by the tool itself (not by go, which runs git for -buildvcs).
func (w *world) tokenInArgs() (found []string, toolGit int) {
	w.t.Helper()
	for _, c := range w.calls() {
		for _, a := range c.Args {
			if w.holdsToken(a) {
				found = append(found, fmt.Sprintf("gh %q", c.Args))
			}
		}
	}
	data, err := os.ReadFile(w.gitLog)
	if err != nil && !os.IsNotExist(err) {
		w.t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		parent, args, _ := strings.Cut(line, "\t")
		if filepath.Base(strings.TrimSpace(parent)) == "mingos-release" {
			toolGit++
		}
		if w.holdsToken(args) {
			found = append(found, "git "+args)
		}
	}
	return found, toolGit
}

// noTokenInArgs: the token is in no argument of gh or git, and the tool's
// own git calls were seen through the shim at all (a git the tool started
// some other way would hide its arguments, and the check would pass on
// go's calls alone).
func (w *world) noTokenInArgs() {
	w.t.Helper()
	found, toolGit := w.tokenInArgs()
	for _, f := range found {
		w.t.Errorf("the token was given as an argument: %s", f)
	}
	if toolGit == 0 {
		w.t.Errorf("the tool itself started no git through PATH; the argument check of git saw none of its calls")
	}
}

// releasesFor is every release carrying tag.
func (s ghState) releasesFor(tag string) []*ghRelease {
	var out []*ghRelease
	for _, r := range s.Releases {
		if r.Tag == tag {
			out = append(out, r)
		}
	}
	return out
}

// assetsOf lists a release's assets the way the tool lists files: name,
// size, and the hex of the server's digest ("" when it has none).
func assetsOf(r *ghRelease) []listed {
	var out []listed
	for _, a := range r.Assets {
		out = append(out, listed{Name: a.Name, Size: a.Size, SHA256: strings.TrimPrefix(a.Digest, "sha256:")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// storedBytes is what the fake keeps for an asset.
func (w *world) storedBytes(a *ghAsset) []byte {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.ghDir, a.Data))
	if err != nil {
		w.t.Fatal(err)
	}
	return data
}

// presetRelease puts a release on the fake GitHub as if an earlier run had
// made it: the files given (name → bytes) as its assets, and, when it is
// published, its tag in the remote at commit.
func (w *world) presetRelease(tag, commit string, draft bool, assets map[string][]byte) {
	w.t.Helper()
	s := w.gh()
	s.NextID++
	r := &ghRelease{ID: s.NextID, Tag: tag, Target: commit, Name: tag, Body: "an earlier run's notes\n", Draft: draft,
		Created: time.Now().UTC().Format(time.RFC3339), Untagged: fmt.Sprintf("untagged-%d", s.NextID)}
	if !draft {
		r.Published, r.Latest = r.Created, true
	}
	for _, name := range names(assets) {
		s.NextID++
		a := &ghAsset{ID: s.NextID, Name: name, Size: int64(len(assets[name])), Digest: "sha256:" + sha(assets[name]),
			State: "uploaded", ContentType: "application/octet-stream", Created: r.Created, Data: filepath.Join("assets", fmt.Sprint(s.NextID))}
		w.write(filepath.Join(w.ghDir, a.Data), string(assets[name]))
		r.Assets = append(r.Assets, a)
	}
	s.Releases = append(s.Releases, r)
	w.saveGH(s)
	if !draft {
		w.tagRemote(tag, commit)
	}
}

// tagRemote puts a lightweight tag into the bare remote.
func (w *world) tagRemote(tag, commit string) {
	w.t.Helper()
	if _, err := gitIn(w.root, append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote), "update-ref", "refs/tags/"+tag, commit); err != nil {
		w.t.Fatal(err)
	}
}

// releaseFiles is the release directory the tool builds for commit c of
// this world's seed: the reference programs plus SHA256SUMS, by name.
func (w *world) releaseFiles(c string) map[string][]byte {
	w.t.Helper()
	w.run(w.env(), "build", c).ok(w.t)
	return dirFiles(w.t, w.releaseDir())
}

// checkListing holds a listing of a release's nine files (the tool's
// output, or a release's assets) to the release of c: exactly the nine
// names; each program the harness's own build of c; SHA256SUMS listed with
// the size and fingerprint of sums, which checkSums accepts.
func checkListing(t *testing.T, what string, got []listed, variant, c string, sums []byte) {
	t.Helper()
	var names []string
	byName := map[string]listed{}
	for _, l := range got {
		names = append(names, l.Name)
		byName[l.Name] = l
	}
	sort.Strings(names)
	if !slices.Equal(names, wantNames) {
		t.Errorf("%s names %q; want exactly %q", what, names, wantNames)
		return
	}
	ref := reference(t, variant, c)
	for _, r := range ref {
		if byName[r.Name] != r {
			t.Errorf("%s has %v; want the build of %s with the intent's flags, %v", what, byName[r.Name], c, r)
		}
	}
	if l := byName[sumsName]; l.Size != int64(len(sums)) || l.SHA256 != sha(sums) {
		t.Errorf("%s has SHA256SUMS %v; want size %d, sha256 %s", what, l, len(sums), sha(sums))
	}
	checkSums(t, sums, ref)
}
