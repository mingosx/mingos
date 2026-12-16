//go:build unix

package main

import (
	"bytes"
	"encoding/base64"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ghByHand runs the world's gh (the fake, through its wrapper) the way the
// tool would, with the token in the environment.
func (w *world) ghByHand(args ...string) {
	w.t.Helper()
	cmd := exec.Command(filepath.Join(w.bin, "gh"), args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", tokenVar + "=" + w.token}
	cmd.Dir = w.root
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("gh %q: %v\n%s", args, err, out)
	}
}

// The oracles' own controls (测试标准「1.6」: a check must be seen to accept the
// right thing before its refusals mean anything; 「1.4」: the stand-in reacts
// as the real gh does). The sequence starts by reading the token's
// account (gh api user). Nothing of the tool runs here: the release is the
// harness's own build of head, and the fake GitHub is driven by hand.
// Oracle: the reference release passes every product check the build tests
// apply (nine files, build information, no home path, SHA256SUMS that the
// real shasum -c accepts in the directory); driving gh in the intent's
// order — create a draft, upload the nine files, read the release, make it
// public and latest — leaves sequenceProblems nothing to say and releaseIs
// satisfied (publicStaysPublic finds nothing, then flags a --clobber upload
// over the public release); the token check is clean, then sees a git call given the
// token; creating the release with the files and without --draft (gh then
// publishes right after its own uploads, with no read in between) is
// flagged by sequenceProblems.
//
//mingos:tier 2
func TestHarnessOraclesAcceptARightReleaseAndARightPublishSequence(t *testing.T) {
	w := newWorld(t, "plain")
	files := referenceFiles(t, "plain", w.seed.head)
	dir := filepath.Join(w.root, "reference-release")
	for n, d := range files {
		w.write(filepath.Join(dir, n), string(d))
	}
	if n := names(dirFiles(t, dir)); !slices.Equal(n, wantNames) {
		t.Fatalf("the reference release holds %q; want %q", n, wantNames)
	}
	for _, n := range wantNames {
		if n == sumsName {
			continue
		}
		checkProgram(t, n, files[n], w.seed.head)
		for _, p := range w.homePaths() {
			if bytes.Contains(files[n], []byte(p)) {
				t.Errorf("the reference %s holds %q", n, p)
			}
		}
	}
	sumsCheck(t, dir)

	var paths []string
	for _, n := range wantNames {
		paths = append(paths, filepath.Join(dir, n))
	}
	w.ghByHand("api", "user")
	w.ghByHand("release", "create", "v0.1.0", "-R", repoName, "--draft", "--target", w.seed.head, "--title", "v0.1.0", "--notes", "mingos v0.1.0, commit "+w.seed.head+"; see README")
	w.ghByHand(append([]string{"release", "upload", "v0.1.0", "-R", repoName}, paths...)...)
	w.ghByHand("release", "view", "v0.1.0", "-R", repoName, "--json", "assets")
	w.ghByHand("release", "edit", "v0.1.0", "-R", repoName, "--draft=false", "--latest")
	if p := sequenceProblems(w.calls()); len(p) != 0 {
		t.Errorf("the right sequence is flagged: %q", p)
	}
	w.releaseIs("plain", "v0.1.0", w.seed.head)
	if p := publicStaysPublic(w.calls(), false); len(p) != 0 {
		t.Errorf("the right sequence is flagged as changing a public release: %q", p)
	}
	// Re-uploading over the public release (--clobber deletes the asset
	// first) is what publicStaysPublic exists to catch.
	w.ghByHand("release", "upload", "v0.1.0", "-R", repoName, "--clobber", paths[0])
	if p := publicStaysPublic(w.calls(), false); len(p) == 0 {
		t.Errorf("re-uploading an asset of the public release is not flagged by publicStaysPublic")
	}

	// The argument check: clean when no argument holds the token, and it
	// sees a git given the token through the shim.
	if found, _ := w.tokenInArgs(); len(found) != 0 {
		t.Errorf("the token check flags a clean world: %q", found)
	}
	git := exec.Command(filepath.Join(w.bin, "git"), "--version", "--x-token="+w.token)
	git.Env = []string{"PATH=/usr/bin:/bin"}
	_ = git.Run() // git refuses the made-up option; the shim has logged the call before
	if found, _ := w.tokenInArgs(); len(found) == 0 {
		t.Errorf("the token check does not see a git given the token as an argument")
	}
	if !w.holdsToken("http.extraheader=AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+w.token))) {
		t.Errorf("the token check does not see the token inside a Basic authorization header")
	}
	if w.holdsToken("http.extraheader=AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:something-else-entirely"))) {
		t.Errorf("the token check sees the token where there is none")
	}

	// The account condition alone: the right sequence but for the account
	// read is flagged for that and nothing else.
	v := newWorld(t, "plain")
	v.ghByHand("release", "create", "v0.1.0", "-R", repoName, "--draft", "--target", v.seed.head, "--title", "v0.1.0", "--notes", "notes")
	v.ghByHand(append([]string{"release", "upload", "v0.1.0", "-R", repoName}, paths...)...)
	v.ghByHand("release", "view", "v0.1.0", "-R", repoName, "--json", "assets")
	v.ghByHand("release", "edit", "v0.1.0", "-R", repoName, "--draft=false", "--latest")
	if p := sequenceProblems(v.calls()); len(p) != 1 || !strings.Contains(p[0], "account") {
		t.Errorf("without the account read, sequenceProblems says %q; want exactly the account problem", p)
	}

	u := newWorld(t, "plain")
	u.ghByHand(append([]string{"release", "create", "v0.1.0", "-R", repoName, "--target", u.seed.head, "--latest", "--notes", "notes"}, paths...)...)
	if p := sequenceProblems(u.calls()); len(p) == 0 {
		t.Errorf("creating and publishing in one gh call, with no read before publishing, is not flagged")
	}
}
