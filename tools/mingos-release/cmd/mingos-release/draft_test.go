//go:build linux || (unix && releasetests)

package main

// The draft subcommand (intent 2026-12-18「发 v0.1.0：托管机器编草稿、三系统装过，他在会话里
// 说「发」才公开」, 怎么做「一个作业用 Go 子命令建草稿（只这一个作业有 `contents: write`）：先删
// 同标签的全部旧草稿，再建草稿、目标写 40 位提交号、传全部文件、读回每个文件的服务端指纹逐个对
// `SHA256SUMS`、说明用固定模板，交出草稿号」). Its command line — draft --commit
// <40 hex> --tag <vX.Y.Z> --from <dir> — and its codes (release_damaged,
// tag_taken, draft_unverified, github_failed, no_token) are the tester's
// contract, asked of the implementation for testability; these tests are
// its record.
//
// The release directory --from names is made here: ten small files named
// as the release format names them (four systems × the root and the
// installer, FORMAT, SHA256SUMS), not real programs — the draft
// uploads bytes and never starts them. Its SHA256SUMS is computed here, by
// the test, from those bytes.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pdTag is the tag of these tests' release.
const pdTag = "v0.1.0"

// pdNames are the ten files of a release (intent ⑥「`FORMAT`…列进 `SHA256SUMS`」;
// four systems × the root and the installer, FORMAT, SHA256SUMS),
// written out by hand, sorted.
var pdNames = []string{
	"FORMAT", "SHA256SUMS",
	"mingos-install_darwin_arm64", "mingos-install_linux_amd64", "mingos-install_linux_arm64", "mingos-install_windows_amd64.exe",
	"mingos_darwin_arm64", "mingos_linux_amd64", "mingos_linux_arm64", "mingos_windows_amd64.exe",
}

// pdRelease is a release directory's content: every file but SHA256SUMS
// holds made-up bytes (FORMAT holds "1\n"), SHA256SUMS the test's own lines
// for them ("<hex>  <name>\n", sorted by name).
func pdRelease(commit string) map[string][]byte {
	files := map[string][]byte{"FORMAT": []byte("1\n")}
	for _, n := range pdNames {
		if n != "FORMAT" && n != "SHA256SUMS" {
			files[n] = []byte("made-up program " + n + " of " + commit + "\n")
		}
	}
	files["SHA256SUMS"] = pdSumsOf(files)
	return files
}

// pdSumsOf is SHA256SUMS for every file of files but SHA256SUMS itself.
func pdSumsOf(files map[string][]byte) []byte {
	var b strings.Builder
	for _, n := range names(files) {
		if n != "SHA256SUMS" {
			fmt.Fprintf(&b, "%s  %s\n", sha(files[n]), n)
		}
	}
	return []byte(b.String())
}

// pdWriteDir writes files into a new directory of the world and returns it.
func pdWriteDir(w *world, name string, files map[string][]byte) string {
	w.t.Helper()
	dir := filepath.Join(w.root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	for n, d := range files {
		w.write(filepath.Join(dir, n), string(d))
	}
	return dir
}

func pdDraftArgs(commit, dir string) []string {
	return []string{"draft", "--commit", commit, "--tag", pdTag, "--from", dir}
}

// pdHasArg says whether a call carries one of the arguments given.
func pdHasArg(c ghCall, args ...string) bool {
	return slices.ContainsFunc(c.Args, func(a string) bool { return slices.Contains(args, a) })
}

// pdPublishes says whether a gh call asks GitHub to make a release public:
// an update carrying draft=false (gh api -F/-f draft=false, gh release edit
// --draft=false), or a creation that does not ask for a draft (GitHub then
// publishes it at once; gh release create publishes after its uploads).
// One predicate for both sides: draft must never match it (intent 测什么
// 「「`draft` 一趟」的任何路径都不发 `draft=false`、不标最新」), publish-draft's one
// write must (its positive control, publishdraft_test.go).
// A gh api call is judged by its body as the fake logged it (Params: from
// -f/-F or --input alike), gh's own commands by their flags.
func pdPublishes(c ghCall) bool {
	switch c.Op {
	case "create":
		return !pdHasArg(c, "--draft", "-d", "--draft=true")
	case "api create":
		d, _ := c.Params["draft"].(bool)
		return !d
	}
	if d, ok := c.Params["draft"].(bool); ok && !d {
		return true
	}
	return pdHasArg(c, "--draft=false")
}

// pdMarksLatest says whether a gh call asks for the release to be the
// latest (make_latest "true" in an api call's body, gh's --latest).
func pdMarksLatest(c ghCall) bool {
	if v, ok := c.Params["make_latest"].(string); ok && v == "true" {
		return true
	}
	return pdHasArg(c, "--latest", "--latest=true")
}

// pdNeverPublished: no call so far asked to make a release public or the
// latest, and no release carrying pdTag is public — the calls and the
// fake's state, both.
func pdNeverPublished(w *world) {
	w.t.Helper()
	for _, c := range w.calls() {
		if pdPublishes(c) || pdMarksLatest(c) {
			w.t.Errorf("draft asked gh to make a release public or the latest: %q", c.Args)
		}
	}
	for _, r := range w.gh().releasesFor(pdTag) {
		if !r.Draft || r.Latest {
			w.t.Errorf("release %d of %s is public (draft %v, latest %v); draft never makes one public", r.ID, pdTag, r.Draft, r.Latest)
		}
	}
	if c, ok := w.remoteRefs()["refs/tags/"+pdTag]; ok {
		w.t.Errorf("the remote has the tag %s (on %s) after draft; it appears only when the release is made public (intent「标签在公开那一刻生成」)", pdTag, c)
	}
}

// pdCleanCalls: what every run here must keep — no call the stand-in does
// not know, no read of /user (the run's token belongs to no user: intent
// 「不再用 `gh api user` 核登录名」), every write made with the run's token, the
// run's token in no output or argument.
func pdCleanCalls(w *world, r result) {
	w.t.Helper()
	cs := w.calls()
	w.noUnsupported(cs)
	if u := w.callsWithOp("api user"); len(u) != 0 {
		w.t.Errorf("gh api user was called: %v; the run's token belongs to no user", u)
	}
	for _, c := range writes(cs) {
		if !c.RunToken {
			w.t.Errorf("a write call came without the run's token: %q (account %q)", c.Args, c.Account)
		}
	}
	w.noRunTokenIn(r)
}

// pdOneDraft is the one release carrying pdTag, which must be a draft.
func pdOneDraft(w *world) *ghRelease {
	w.t.Helper()
	rs := w.gh().releasesFor(pdTag)
	if len(rs) != 1 {
		w.t.Fatalf("%d releases carry %s; want exactly one draft", len(rs), pdTag)
	}
	if !rs[0].Draft {
		w.t.Fatalf("release %d of %s is not a draft", rs[0].ID, pdTag)
	}
	return rs[0]
}

// pdDraftHolds: the draft's assets are exactly files, each uploaded whole,
// its server fingerprint that of the file's bytes and its stored bytes the
// file's.
func pdDraftHolds(w *world, r *ghRelease, files map[string][]byte) {
	w.t.Helper()
	var got []string
	for _, a := range r.Assets {
		got = append(got, a.Name)
		want, ok := files[a.Name]
		switch {
		case !ok:
			w.t.Errorf("the draft holds %s, not a file of the release", a.Name)
		case a.State != "uploaded" || a.Digest != "sha256:"+sha(want) || !bytes.Equal(w.storedBytes(a), want):
			w.t.Errorf("the draft's %s: state %q, digest %q, bytes as given %v; want uploaded, sha256:%s, true",
				a.Name, a.State, a.Digest, bytes.Equal(w.storedBytes(a), want), sha(want))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, names(files)) {
		t := w.t
		t.Errorf("the draft holds %q; want %q", got, names(files))
	}
}

// Intent 怎么做「先删同标签的全部旧草稿，再建草稿、目标写 40 位提交号、传全部文件、读回每个文件
// 的服务端指纹逐个对 `SHA256SUMS`、说明用固定模板，交出草稿号」; 测什么「标签在公开那一刻生成：
// 建完草稿远端没有 `v0.1.0` 标签、草稿目标是那个 40 位提交」「「`draft` 一趟」的任何路径都不发
// `draft=false`、不标最新」「两个 Go 子命令在临时令牌调 `/user` 失败时照常工作」; the old
// publish's rules「说明不带 @」 (AGENTS.md: the notes are a fixed template),
// no word of the list in the name or the notes, no prerelease.
// Oracle: the fake GitHub's state after the run — one draft of v0.1.0,
// target the full commit, named v0.1.0, its notes holding the tag and the
// full commit and no "@", the ten files whole with the server's
// fingerprints those of the bytes given — and the output's draft_id that
// draft's id, its files' sha256 the server's; the remote holds no tag;
// the writes are one creation, then uploads only; nothing asked to make a
// release public or the latest; every write with the run's token (whose
// /user answers 403), no gh api user.
//
//mingos:tier 2
func TestDraftCreatesOneDraftOnTheFullCommitUploadsEveryFileAndHoldsTheServerFingerprintsToSHA256SUMS(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	rel := pdRelease(head)
	dir := pdWriteDir(w, "release", rel)
	res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	obj := res.ok(t)
	r := pdOneDraft(w)
	if r.Target != head || r.Name != pdTag {
		t.Errorf("the draft's target %q, name %q; want %s, %s", r.Target, r.Name, head, pdTag)
	}
	if !strings.Contains(r.Body, pdTag) || !strings.Contains(r.Body, head) || strings.Contains(r.Body, "@") {
		t.Errorf("the draft's notes %q; want the fixed template naming %s and %s, no @", r.Body, pdTag, head)
	}
	// The old publish's checkNotes / checkPage (review r1 高2): the commit's
	// author is quillfeather, a word of the list, and its message holds
	// "@quillfeather" — notes or a title made from the commit would carry
	// it; the list is in no step but the build's, so only the fixed
	// template keeps it out. And a prerelease is never the latest.
	for what, text := range map[string]string{"name": r.Name, "notes": r.Body} {
		for _, word := range r3Words() {
			if strings.Contains(strings.ToLower(text), word) {
				t.Errorf("the draft's %s holds a word of the list (%s…)", what, word[:2])
			}
		}
	}
	if r.Prerelease {
		t.Errorf("the draft is a prerelease; GitHub never makes a prerelease the latest")
	}
	pdDraftHolds(w, r, rel)
	if got := field[int64](t, obj, "draft_id"); got != r.ID {
		t.Errorf("draft_id %d; want the draft's id %d", got, r.ID)
	}
	if str(t, obj, "tag") != pdTag || str(t, obj, "commit") != head {
		t.Errorf("output tag %q, commit %q; want %s, %s", str(t, obj, "tag"), str(t, obj, "commit"), pdTag, head)
	}
	if got, want := files(t, obj), assetsOf(r); mustJSON(got) != mustJSON(want) {
		t.Errorf("output files %v; want the draft's assets as the server reports them, %v", got, want)
	}
	ws := writes(w.calls())
	if len(ws) == 0 || ws[0].Op != "create" && ws[0].Op != "api create" {
		t.Errorf("the first write is %v; want the draft's creation (no old draft to delete)", ws)
	}
	for _, c := range ws[min(1, len(ws)):] {
		if c.Op != "upload" && c.Op != "api upload" {
			t.Errorf("after the creation, a write other than an upload: %q", c.Args)
		}
	}
	pdNeverPublished(w)
	pdCleanCalls(w, res)
	out, code := actGH(w, w.runToken(), "api", "user")
	if code == 0 || !strings.Contains(string(out), "Resource not accessible by integration") {
		t.Errorf("control: the run's token asking for /user exited %d with %s; want the 403", code, out)
	}
}

// Intent 怎么做「先删同标签的全部旧草稿」; 测什么「「`draft` 一趟」中途被取消再重跑 → 同标签草稿仍
// 只有 1 份、文件齐、指纹等于 `SHA256SUMS`」「…零误删」; the old publish's case of a
// draft another commit left (TestPublishOfADraftLeftByAnotherCommit…).
// Oracle: the fake's state — before the run two drafts of v0.1.0 (the half
// of a cancelled run, three files, and a whole one on the parent commit),
// a draft of v0.0.9 and a public release v0.0.8; after it exactly one
// draft of v0.1.0, not one of the old ids, whole, on the commit; v0.0.9's
// draft and v0.0.8 byte for byte as before; the writes are deletions
// first, then one creation, then uploads; no deletion names another id.
//
//mingos:tier 2
func TestDraftDeletesEveryOldDraftOfItsTagFirstAndTouchesNoOtherRelease(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head, parent := w.seed.head, w.seed.base
	files := pdRelease(head)
	old := pdRelease(parent)
	half := map[string][]byte{}
	for _, n := range pdNames[:3] {
		half[n] = files[n]
	}
	w.presetRelease(pdTag, head, true, half)
	w.presetRelease(pdTag, parent, true, old)
	w.presetRelease("v0.0.9", parent, true, old)
	w.presetRelease("v0.0.8", parent, false, old)
	s := w.gh()
	var oldIDs []int64
	for _, r := range s.releasesFor(pdTag) {
		oldIDs = append(oldIDs, r.ID)
	}
	others := mustJSON(append(s.releasesFor("v0.0.9"), s.releasesFor("v0.0.8")...))
	dir := pdWriteDir(w, "release", files)
	res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	obj := res.ok(t)
	r := pdOneDraft(w)
	if slices.Contains(oldIDs, r.ID) {
		t.Errorf("the draft left is old draft %d; want a new one", r.ID)
	}
	if r.Target != head {
		t.Errorf("the draft's target %q; want %s", r.Target, head)
	}
	pdDraftHolds(w, r, files)
	if got := field[int64](t, obj, "draft_id"); got != r.ID {
		t.Errorf("draft_id %d; want %d", got, r.ID)
	}
	after := w.gh()
	if got := mustJSON(append(after.releasesFor("v0.0.9"), after.releasesFor("v0.0.8")...)); got != others {
		t.Errorf("releases of other tags changed:\nbefore %s\nafter  %s", others, got)
	}
	ws := writes(w.calls())
	created := slices.IndexFunc(ws, func(c ghCall) bool { return c.Op == "create" || c.Op == "api create" })
	if created < 0 {
		t.Fatalf("no creation among the writes %v", ws)
	}
	for i, c := range ws {
		del := strings.Contains(c.Op, "delete")
		if del && i > created {
			t.Errorf("a deletion after the creation: %q", c.Args)
		}
		if !del && i < created {
			t.Errorf("a write before the creation that is not a deletion: %q", c.Args)
		}
	}
	pdNeverPublished(w)
	pdCleanCalls(w, res)
}

// Intent 替身「上传中途断」; 测什么「「`draft` 一趟」中途被取消再重跑 → 同标签草稿仍只有 1 份、
// 文件齐、指纹等于 `SHA256SUMS`」; the old publish's rule that a stop leaves the
// draft for a rerun to finish (TestPublishStopsAtTheDraftWhenAnUploadFails…).
// Oracle: the fake fails the fifth upload with HTTP 502 (and leaves an
// empty asset); the run exits with github_failed and an error object whose
// run.wrote lists its write calls; a second run, the fault gone, exits 0
// and leaves exactly one draft of v0.1.0, whole, fingerprints right;
// nothing public in either.
//
//mingos:tier 2
func TestDraftStoppedByAFailedUploadLeavesNothingPublicAndARerunEndsWithOneWholeDraft(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	files := pdRelease(head)
	dir := pdWriteDir(w, "release", files)
	s := w.gh()
	four := 4
	s.Faults.FailUploadAfter = &four
	w.saveGH(s)
	first := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	obj := first.errorObject(t, "github_failed")
	var run struct {
		Wrote []string `json:"wrote"`
	}
	if raw, ok := obj["run"]; !ok || json.Unmarshal(raw, &run) != nil || len(run.Wrote) == 0 {
		t.Errorf("the error object's run.wrote %s; want the write calls this run made (the creation and the uploads)", obj["run"])
	}
	pdNeverPublished(w)
	s = w.gh()
	s.Faults.FailUploadAfter = nil
	w.saveGH(s)
	second := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	obj = second.ok(t)
	r := pdOneDraft(w)
	pdDraftHolds(w, r, files)
	if got := field[int64](t, obj, "draft_id"); got != r.ID {
		t.Errorf("draft_id %d; want %d", got, r.ID)
	}
	pdNeverPublished(w)
	pdCleanCalls(w, second)
}

// Intent 替身「缺指纹」; 怎么做「读回每个文件的服务端指纹逐个对 `SHA256SUMS`」; 测什么「预演用
// 的草稿就是最后公开的那份：冒烟装的文件指纹 = 草稿服务端指纹 = …」; the old publish's
// TestPublishStopsAtTheDraftWhenAServerFingerprintIsWrong….
// Oracle: the fake reports one asset with a null digest, or stores one
// asset with its last byte changed (its digest that of what it stored):
// the run exits with draft_unverified; nothing asked to make a release
// public; the control row — no fault — exits 0.
//
//mingos:tier 2
func TestDraftWhoseReadBackDoesNotProveEveryFileIsRefusedAsUnverifiedAndNeverPublished(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	files := pdRelease(head)
	for _, row := range []struct {
		name  string
		fault func(*ghFaults)
		want  string
	}{
		{"no fault: the draft is proved", func(*ghFaults) {}, ""},
		{"the server reports no fingerprint for one file: draft_unverified", func(f *ghFaults) { f.NullDigest = []string{"mingos_linux_arm64"} }, "draft_unverified"},
		{"the server stored one file with a byte changed: draft_unverified", func(f *ghFaults) { f.Corrupt = []string{"FORMAT"} }, "draft_unverified"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			dir := pdWriteDir(w, "release-"+fmt.Sprint(len(row.name)), files)
			s := w.gh()
			row.fault(&s.Faults)
			w.saveGH(s)
			res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
			if row.want == "" {
				res.ok(t)
			} else {
				res.errorObject(t, row.want)
			}
			pdNeverPublished(w)
			pdCleanCalls(w, res)
		})
	}
}

// Intent 怎么做「`draft` 守门另要求…远端没有 `v0.1.0` 标签、没有已公开的同标签发布」(the
// draft subcommand, the last step before the writes and the first that
// knows the tag, checks it: the tester's reading — the guard runs before the build and knows no version); 他要什么「标签在公开那一刻生成」; 替身「422 标签被
// 不可改发布用过」; the old publish's TestPublishRefusesWhenTheTagNamesAnotherCommit.
// Oracle: with the remote's tag on another commit, on the commit itself,
// or a public release of the tag (its tag removed), the run exits with
// tag_taken and gh received no write; with the tag name used by an
// immutable release (the fake answers the creation with 422), the run
// exits with github_failed, its details holding GitHub's text, and no
// release of the tag is left. The control row: none of these, exit 0.
//
//mingos:tier 2
func TestDraftRefusesATagThatIsAlreadyTakenBeforeAnyWrite(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head, parent := base.seed.head, base.seed.base
	files := pdRelease(head)
	for _, row := range []struct {
		name    string
		setup   func(w *world)
		want    string
		noWrite bool
	}{
		{"no tag, no release: the draft is made", func(*world) {}, "", false},
		{"the remote's tag on another commit: tag_taken", func(w *world) { w.tagRemote(pdTag, parent) }, "tag_taken", true},
		{"the remote's tag on the commit itself: tag_taken", func(w *world) { w.tagRemote(pdTag, head) }, "tag_taken", true},
		{"a public release of the tag whose tag is gone: tag_taken", func(w *world) {
			w.presetRelease(pdTag, head, false, files)
			env := append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote)
			if _, err := gitIn(w.root, env, "update-ref", "-d", "refs/tags/"+pdTag); err != nil {
				w.t.Fatal(err)
			}
		}, "tag_taken", true},
		{"the tag name was used by an immutable release: github_failed, no draft left", func(w *world) { w.useImmutableTag(pdTag) }, "github_failed", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			env := append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote)
			_, _ = gitIn(w.root, env, "update-ref", "-d", "refs/tags/"+pdTag)
			row.setup(w)
			before := mustJSON(w.gh().Releases)
			dir := pdWriteDir(w, "release-"+fmt.Sprint(len(row.name)), files)
			res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
			switch {
			case row.want == "":
				res.ok(t)
				pdOneDraft(w)
			case row.noWrite:
				res.errorObject(t, row.want)
				w.noWrites()
				if got := mustJSON(w.gh().Releases); got != before {
					t.Errorf("the releases changed on a refusal:\nbefore %s\nafter  %s", before, got)
				}
			default:
				obj := res.errorObject(t, row.want)
				if !strings.Contains(string(obj["details"]), "tag_name was used by an immutable release") {
					t.Errorf("details %s; want GitHub's own text of the 422", obj["details"])
				}
				if rs := w.gh().releasesFor(pdTag); len(rs) != 0 {
					t.Errorf("%d releases of %s left after the refused creation; want none", len(rs), pdTag)
				}
			}
			pdCleanCalls(w, res)
		})
	}
}

// Intent 怎么做「它们与草稿是同一批字节，由「编出的文件 = `SHA256SUMS` = 草稿服务端指纹」这条链
// 钉住」(the first link: what --from holds is what SHA256SUMS vouches for);
// 测什么「「⑥发布格式…」…缺 `FORMAT` → 拒」(the release format's ten files).
// Oracle: --from with a program missing, a file more, one byte of a
// program changed (SHA256SUMS as it was), or FORMAT missing (its line
// taken out of SHA256SUMS too) exits with release_damaged and gh receives
// no write; the control — the ten files as made — exits 0.
//
//mingos:tier 2
func TestDraftRefusesAReleaseDirectoryThatIsNotTheTenFilesSHA256SUMSVouchesFor(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	for _, row := range []struct {
		name string
		edit func(files map[string][]byte)
		want string
	}{
		{"the ten files as made: the draft is made", func(map[string][]byte) {}, ""},
		{"a program missing: release_damaged", func(f map[string][]byte) { delete(f, "mingos_linux_amd64"); f["SHA256SUMS"] = pdSumsOf(f) }, "release_damaged"},
		{"a file more: release_damaged", func(f map[string][]byte) {
			f["mingos_darwin_amd64"] = []byte("an Intel Mac build\n")
			f["SHA256SUMS"] = pdSumsOf(f)
		}, "release_damaged"},
		{"one byte of a program changed: release_damaged", func(f map[string][]byte) {
			b := f["mingos-install_windows_amd64.exe"]
			b[len(b)-2] ^= 1
		}, "release_damaged"},
		{"FORMAT missing: release_damaged", func(f map[string][]byte) { delete(f, "FORMAT"); f["SHA256SUMS"] = pdSumsOf(f) }, "release_damaged"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			files := pdRelease(head)
			row.edit(files)
			dir := pdWriteDir(w, "release-"+fmt.Sprint(len(row.name)), files)
			res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
			if row.want == "" {
				res.ok(t)
			} else {
				res.errorObject(t, row.want)
				w.noWrites()
			}
			pdCleanCalls(w, res)
		})
	}
}

// Intent 他要什么「每次发版抬中间那位、只修错抬最后一位，不加 -beta 后缀」; 测什么「这一版就是
// v0.1.0：标签是 `v` 加两个程序的 `--version`，没有后缀」; 怎么做「目标写 40 位提交号」;
// 开发标准「3.2」(a usage error exits 2).
// Oracle: the same command line with every argument right exits 0 — so a
// tool without draft cannot pass the rows below; then --tag v0.1.0-beta,
// --tag 0.1.0, a short or an upper-case --commit, and no --from exit 2
// with the code usage and no gh call.
//
//mingos:tier 2
func TestDraftRefusesATagWithASuffixOrACommitThatIsNotFortyHexAsAUsageError(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	dir := pdWriteDir(w, "release", pdRelease(head))
	w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...).ok(t)
	for _, args := range [][]string{
		{"draft", "--commit", head, "--tag", "v0.1.0-beta", "--from", dir},
		{"draft", "--commit", head, "--tag", "0.1.0", "--from", dir},
		{"draft", "--commit", head[:12], "--tag", pdTag, "--from", dir},
		{"draft", "--commit", strings.ToUpper(head), "--tag", pdTag, "--from", dir},
		{"draft", "--commit", head, "--tag", pdTag},
	} {
		t.Run(strings.Join(args[1:], " "), func(t *testing.T) {
			n := len(w.calls())
			res := w.run(w.runnerEnv(head), args...)
			res.errorObject(t, "usage")
			if cs := w.calls()[n:]; len(cs) != 0 {
				t.Errorf("a usage error called gh: %v", cs)
			}
		})
	}
}

// Intent 怎么做「两个 Go 子命令只认这次运行 GitHub 发的临时令牌」; 他要什么「发布页上的发布人显示
// 成 `github-actions[bot]`…两者都指不到他」(gh's stored login on the development
// machine is his own account: a gh call without GH_TOKEN would go through
// as him).
// Oracle: with GH_TOKEN empty and the run's token in GITHUB_TOKEN, or
// GH_TOKEN unset (the stored login there), draft and publish-draft exit
// with no_token before any gh call; the controls (GH_TOKEN the run's token)
// pass, for draft and for publish-draft.
//
//mingos:tier 2
func TestDraftAndPublishDraftTakeTheTokenOnlyFromGHTokenAndNeverFallBackToTheStoredLogin(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	files := pdRelease(head)
	dir := pdWriteDir(w, "release", files)
	sums := sha(files["SHA256SUMS"])
	for _, row := range []struct {
		name  string
		extra []string
	}{
		{"GH_TOKEN empty, the run's token in GITHUB_TOKEN", []string{tokenVar + "=", "GITHUB_TOKEN=" + w.runToken()}},
		{"GH_TOKEN unset, gh's stored login there", []string{tokenVar}},
	} {
		for _, args := range [][]string{
			pdDraftArgs(head, dir),
			{"publish-draft", "--commit", head, "--draft-id", "1001", "--sums", sums, "--yes"},
		} {
			t.Run(args[0]+": "+row.name, func(t *testing.T) {
				n := len(w.calls())
				res := w.run(w.runnerEnv(head, row.extra...), args...)
				res.errorObject(t, "no_token")
				if cs := w.calls()[n:]; len(cs) != 0 {
					t.Errorf("refused for the token after gh calls %v; want none", cs)
				}
				w.noRunTokenIn(res)
			})
		}
	}
	res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	res.ok(t)
	pdCleanCalls(w, res)
	// The same control for publish-draft (review r1 低2): with the run's
	// token in GH_TOKEN it gets past the token and reaches GitHub — here
	// a ready state, previewed — so its no_token rows above are about the
	// token, not about a command that never calls gh.
	f := actFresh(w, t)
	p := pdMakeReady(f, head)
	n := len(f.calls())
	pres := f.run(f.runnerEnv(f.mainHead()), p.args("--dry-run")...)
	pres.ok(t)
	if len(f.calls()[n:]) == 0 {
		t.Errorf("publish-draft with the run's token made no gh call; the control must reach GitHub")
	}
	pdCleanCalls(f, pres)
}
