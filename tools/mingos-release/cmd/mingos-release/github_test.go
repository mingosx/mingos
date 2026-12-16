//go:build unix

package main

// The harness's side of the fake GitHub (testdata/fakegh): its state file
// as the tests read and preset it, and its call log.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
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
}

type ghFaults struct {
	FailUploadAfter *int     `json:"fail_upload_after,omitempty"`
	Corrupt         []string `json:"corrupt,omitempty"`
}

type ghState struct {
	Repo     string       `json:"repo"`
	TokenSHA string       `json:"token_sha256"`
	NextID   int64        `json:"next_id"`
	Uploaded int          `json:"uploaded"`
	Releases []*ghRelease `json:"releases"`
	Faults   ghFaults     `json:"faults"`
}

type ghCall struct {
	Args    []string `json:"args"`
	Op      string   `json:"op"`
	Write   bool     `json:"write"`
	TokenOK bool     `json:"token_ok"`
	Exit    int      `json:"exit"`
}

func (w *world) ghStatePath() string { return filepath.Join(w.ghDir, "state.json") }

// initGitHub writes the empty state: the one repository and the token the
// fake accepts (by its SHA-256).
func (w *world) initGitHub() {
	w.t.Helper()
	w.saveGH(ghState{Repo: repoName, TokenSHA: sha([]byte(w.token)), NextID: 1000})
}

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

// noTokenInArgs: the token is in no argument of gh or git (intent 测什么「进程
// 参数里看不到令牌」).
func (w *world) noTokenInArgs() {
	w.t.Helper()
	for _, c := range w.calls() {
		for _, a := range c.Args {
			if strings.Contains(a, w.token) {
				w.t.Errorf("gh was given the token as an argument: %q", c.Args)
			}
		}
	}
	data, err := os.ReadFile(w.gitLog)
	if err != nil && !os.IsNotExist(err) {
		w.t.Fatal(err)
	}
	if bytes.Contains(data, []byte(w.token)) {
		w.t.Errorf("git was given the token as an argument")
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

// wantListing is the nine files of a release of c — the harness's own
// build of the eight programs and their SHA256SUMS — as the tool lists
// them.
func wantListing(t *testing.T, variant, c string) []listed {
	t.Helper()
	ref := reference(t, variant, c)
	sums := []byte(wantSums(ref))
	out := append(slices.Clone(ref), listed{Name: sumsName, Size: int64(len(sums)), SHA256: sha(sums)})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
