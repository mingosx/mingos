//go:build linux || (unix && releasetests)

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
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
// as the real gh does). Nothing of the tool runs here: the release is the
// harness's own build of head, and the fake GitHub is driven by hand.
// Oracle: the reference release passes every product check the build tests
// apply (the release's files, build information, no home path, SHA256SUMS
// that the real shasum -c accepts in the directory); pdPublishes and
// pdMarksLatest — the predicates by which draft must never publish
// (draft_test.go) and publish-draft's one write must (publishdraft_test.go)
// — say no to creating a draft (gh release create --draft, POST with
// draft=true) and to uploading, yes to each way of making a release public
// (PATCH draft=false, gh release edit --draft=false, gh release create
// without --draft) and of marking it the latest; the token check is clean,
// then sees a git call given the token.
// (The old publish's sequence oracle — account read first, draft, upload,
// read, publish — went with publish: intent ①「`publish` 退役」.)
//
//mingos:tier 2
func TestHarnessOraclesAcceptARightReleaseAndTellPublishingCallsApart(t *testing.T) {
	t.Parallel()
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
		if n == sumsName || n == "FORMAT" {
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
	rel := "repos/" + repoName + "/releases"
	for _, row := range []struct {
		args              []string
		publishes, latest bool
	}{
		{[]string{"release", "create", "v0.1.0", "-R", repoName, "--draft", "--target", w.seed.head, "--title", "v0.1.0", "--notes", "notes"}, false, false},
		{append([]string{"release", "upload", "v0.1.0", "-R", repoName}, paths...), false, false},
		{[]string{"api", rel, "-X", "POST", "-f", "tag_name=v0.2.0", "-f", "target_commitish=" + w.seed.head, "-F", "draft=true"}, false, false},
		{[]string{"release", "edit", "v0.1.0", "-R", repoName, "--draft=false", "--latest"}, true, true},
		{[]string{"api", rel, "-X", "POST", "-f", "tag_name=v0.3.0", "-f", "target_commitish=" + w.seed.head, "-f", "make_latest=true"}, true, true},
		{[]string{"release", "create", "v0.4.0", "-R", repoName, "--target", w.seed.head, "--notes", "notes"}, true, false},
	} {
		n := len(w.calls())
		w.ghByHand(row.args...)
		cs := w.calls()[n:]
		if len(cs) != 1 {
			t.Fatalf("gh %q logged %d calls", row.args, len(cs))
		}
		if pdPublishes(cs[0]) != row.publishes || pdMarksLatest(cs[0]) != row.latest {
			t.Errorf("gh %q (op %q): pdPublishes %v, pdMarksLatest %v; want %v, %v", row.args, cs[0].Op, pdPublishes(cs[0]), pdMarksLatest(cs[0]), row.publishes, row.latest)
		}
	}
	var draftID int64
	for _, r := range w.gh().releasesFor("v0.2.0") {
		draftID = r.ID
	}
	n := len(w.calls())
	w.ghByHand("api", fmt.Sprintf("%s/%d", rel, draftID), "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.2.0", "-f", "make_latest=true")
	if c := w.calls()[n]; !pdPublishes(c) || !pdMarksLatest(c) {
		t.Errorf("PATCH draft=false make_latest=true (op %q) is not seen as publishing and marking the latest", c.Op)
	}
	if r := w.gh().releasesFor("v0.2.0"); len(r) != 1 || r[0].Draft {
		t.Errorf("control of the stand-in: the PATCH did not make v0.2.0 public: %v", mustJSON(r))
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
}
