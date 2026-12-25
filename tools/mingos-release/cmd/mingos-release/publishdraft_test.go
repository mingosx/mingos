//go:build linux || (unix && releasetests)

package main

// The publish-draft subcommand (intent 2026-12-18「发 v0.1.0：托管机器编草稿、三系统装过，
// 他在会话里说「发」才公开」, 怎么做「`publish` 一趟：守门之外再核——有一趟该提交的 `draft` 全绿、
// 它交出的草稿号等于 `draft_id` 且就是现在那份草稿；草稿里的文件指纹没变、`SHA256SUMS` 的 sha256
// 等于 `sums`；这个提交与现在的主干头之间 `.github/workflows/` 没有差别…；远端没有 `v0.1.0` 标签，
// 或已有且对着一份已公开、指向这个提交的发布（这时只读核对，报本已达成）。Go 子命令发一次公开调用
// （`draft=false`、带标签名、标成最新），结局只凭读回定（不再是草稿、`immutable=true`、标签指向那个
// 提交、文件等于 `SHA256SUMS`）」). Its command line — publish-draft --commit
// --draft-id --sums (--dry-run | --yes) — its codes and its output are the
// tester's contract, asked of the implementation for testability (these
// tests are its record); --dry-run and --yes because making a
// release public cannot be taken back (开发标准「3.7」: a destructive write has a
// preview and needs --yes when nobody is there).
//
// The draft is put on the fake GitHub by the test (presetRelease), not by
// the draft subcommand: these tests stand on their own.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pdReady is the state publish-draft publishes from: one draft of pdTag on
// commit, holding the release's ten files (the server's fingerprints those
// of the bytes); a completed, green run of release.yml titled "draft
// <commit>" that handed over that draft's id; the immutable-releases
// setting on; no tag. It returns the draft's id, the files and --sums
// (the sha256 of SHA256SUMS's bytes).
type pdReady struct {
	commit string
	id     int64
	files  map[string][]byte
	sums   string
	// name and body are the draft's as he saw it (review r3 低1): the
	// release made public keeps them.
	name, body string
}

func pdMakeReady(w *world, commit string) pdReady {
	w.t.Helper()
	files := pdRelease(commit)
	w.presetRelease(pdTag, commit, true, files)
	rs := w.gh().releasesFor(pdTag)
	id := rs[len(rs)-1].ID
	w.releaseRun(actReleaseRun{Stage: "draft", SHA: commit, Conclusion: "success", DraftID: id})
	w.setImmutableReleases(true)
	return pdReady{commit: commit, id: id, files: files, sums: sha(files["SHA256SUMS"]), name: rs[len(rs)-1].Name, body: rs[len(rs)-1].Body}
}

func (p pdReady) args(mode ...string) []string {
	return append([]string{"publish-draft", "--commit", p.commit, "--draft-id", strconv.FormatInt(p.id, 10), "--sums", p.sums}, mode...)
}

// pdReleaseByID is the release of the fake with id; nil when there is none.
func pdReleaseByID(w *world, id int64) *ghRelease {
	w.t.Helper()
	for _, r := range w.gh().Releases {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// pdPublicAsReady: the release p.id is public, immutable and the latest,
// the remote's tag names p.commit, its assets are p.files with the
// server's fingerprints theirs, and its name and notes are the draft's
// (review r3 低1; intent 怎么做「说明用固定模板」, 他要什么「公开仓里不留能指到他本人…的
// 字样」: the call that makes it public rewrites neither).
func pdPublicAsReady(w *world, p pdReady) {
	w.t.Helper()
	r := pdReleaseByID(w, p.id)
	if r == nil {
		w.t.Fatalf("release %d is gone", p.id)
	}
	if r.Draft || !r.Immutable || !r.Latest || r.Tag != pdTag {
		w.t.Errorf("release %d: draft %v, immutable %v, latest %v, tag %q; want public, immutable, latest, %s", r.ID, r.Draft, r.Immutable, r.Latest, r.Tag, pdTag)
	}
	if got := w.remoteRefs()["refs/tags/"+pdTag]; got != p.commit {
		w.t.Errorf("the remote's tag %s names %q; want %s", pdTag, got, p.commit)
	}
	if r.Name != p.name || r.Body != p.body {
		w.t.Errorf("release %d public with name %q and notes %q; want the draft's, %q and %q", r.ID, r.Name, r.Body, p.name, p.body)
	}
	pdDraftHolds(w, r, p.files)
}

// pdOnePublishingWrite: the run made exactly one write call (of those from
// call n of the log on), and it is the one that makes the release public —
// draft=false, the tag named, the latest. pdPublishes and pdMarksLatest
// must match it: their positive control (draft_test.go uses them to say
// draft never sends either).
func pdOnePublishingWrite(w *world, n int) {
	w.t.Helper()
	ws := writes(w.calls()[n:])
	if len(ws) != 1 {
		w.t.Fatalf("the run made %d write calls %v; want exactly one, the call that makes the draft public", len(ws), ws)
	}
	c := ws[0]
	if !pdPublishes(c) || !pdMarksLatest(c) {
		w.t.Errorf("the one write %q does not make the release public and the latest (draft=false, make_latest=true)", c.Args)
	}
	if tag, _ := c.Params["tag_name"].(string); !(c.Op == "edit" || tag == pdTag) {
		w.t.Errorf("the one write %q does not name the tag (tag_name): without it GitHub takes the draft off its tag (cli/cli#5422)", c.Args)
	}
	if !c.RunToken {
		w.t.Errorf("the publishing call came without the run's token: %q", c.Args)
	}
}

// Intent 怎么做「Go 子命令发一次公开调用（`draft=false`、带标签名、标成最新），结局只凭读回定（不再
// 是草稿、`immutable=true`、标签指向那个提交、文件等于 `SHA256SUMS`）」; 测什么「开「发布后不可改」：
// 公开后读回 `immutable=true`」「标签在公开那一刻生成：…公开后标签指向的提交 = 编的提交」「预演用的
// 草稿就是最后公开的那份：…草稿服务端指纹 = 公开后的文件指纹 = 摆给他的那份 `SHA256SUMS`」; the
// old publish's rules「先草稿再公开」「公开后只读」.
// Oracle: the fake's state after the run — release N public, immutable,
// the latest, its files those of the draft; the remote's tag on the
// commit; the call log — exactly one write, the publishing call, made
// with the run's token; the output — outcome published, dry_run false,
// release_id N, tag, commit, immutable true, url, the files with the
// server's fingerprints.
//
//mingos:tier 2
func TestPublishDraftMakesTheDraftHeSawPublicWithOneCallAndJudgesItByTheReleaseReadBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	p := pdMakeReady(w, w.seed.head)
	n := len(w.calls())
	res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
	obj := res.ok(t)
	pdOnePublishingWrite(w, n)
	pdPublicAsReady(w, p)
	if str(t, obj, "outcome") != "published" || field[bool](t, obj, "dry_run") || !field[bool](t, obj, "immutable") {
		t.Errorf("outcome %s, dry_run %s, immutable %s; want published, false, true", obj["outcome"], obj["dry_run"], obj["immutable"])
	}
	if field[int64](t, obj, "release_id") != p.id || str(t, obj, "tag") != pdTag || str(t, obj, "commit") != p.commit || str(t, obj, "url") == "" {
		t.Errorf("release_id %s, tag %s, commit %s, url %s; want %d, %s, %s, the release's page", obj["release_id"], obj["tag"], obj["commit"], obj["url"], p.id, pdTag, p.commit)
	}
	if got, want := files(t, obj), assetsOf(pdReleaseByID(w, p.id)); mustJSON(got) != mustJSON(want) {
		t.Errorf("output files %v; want the release's assets as read back, %v", got, want)
	}
	pdCleanCalls(w, res)
}

// Intent 他要什么「他没说「发」之前，任何东西都不公开」; 开发标准「3.7」(a destructive write
// previews with --dry-run, needs --yes when nobody is there, and both
// exclude each other) — the old publish's TestPublishDryRun… and
// TestPublishWithoutDryRunOrYesRefuses….
// Oracle: --dry-run exits 0 with outcome published and dry_run true, gh
// received no write and release N is still a draft with no tag; neither
// switch exits with confirmation_required before any gh call, its hint
// naming --yes; both exit 2 with usage.
//
//mingos:tier 2
func TestPublishDraftPreviewsWithDryRunAndWithoutYesPublishesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	p := pdMakeReady(w, w.seed.head)
	before := mustJSON(w.gh().Releases)
	res := w.run(w.runnerEnv(w.mainHead()), p.args("--dry-run")...)
	obj := res.ok(t)
	if str(t, obj, "outcome") != "published" || !field[bool](t, obj, "dry_run") {
		t.Errorf("a dry run's outcome %s, dry_run %s; want published, true", obj["outcome"], obj["dry_run"])
	}
	w.noWrites()
	if got := mustJSON(w.gh().Releases); got != before {
		t.Errorf("a dry run changed the releases:\nbefore %s\nafter  %s", before, got)
	}
	if _, ok := w.remoteRefs()["refs/tags/"+pdTag]; ok {
		t.Errorf("a dry run made the tag")
	}
	pdCleanCalls(w, res)

	n := len(w.calls())
	refused := w.run(w.runnerEnv(w.mainHead()), p.args()...).errorObject(t, "confirmation_required")
	// 开发标准「3.7」「破坏性操作在无人在场时必须显式 `--yes`，缺了就失败，并写明要加什么」
	// (review r2 低7): the hint names --yes.
	if hint := str(t, refused, "hint"); !strings.Contains(hint, "--yes") {
		t.Errorf("confirmation_required's hint %q does not say to add --yes", hint)
	}
	if cs := w.calls()[n:]; len(cs) != 0 {
		t.Errorf("without --yes or --dry-run gh was called: %v", cs)
	}
	w.run(w.runnerEnv(w.mainHead()), p.args("--dry-run", "--yes")...).errorObject(t, "usage")
	if cs := w.calls()[n:]; len(cs) != 0 {
		t.Errorf("a usage error called gh: %v", cs)
	}
}

// pdPushToMain moves the remote's main one commit ahead, from another
// clone, with rel (a path from the repository's root) written.
func pdPushToMain(w *world, rel string) string {
	w.t.Helper()
	other := r10FreshDir(w, "pd-elsewhere-"+strings.ReplaceAll(rel, "/", "-"))
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	if _, err := gitIn(w.root, env, "clone", "-q", w.remote, other); err != nil {
		w.t.Fatal(err)
	}
	w.write(filepath.Join(other, rel), "changed elsewhere: "+rel+"\n")
	pin := pinned(env, other)
	for _, args := range [][]string{{"add", "--", rel}, {"commit", "-q", "-m", "change " + rel}, {"push", "-q", "origin", "HEAD:refs/heads/main"}} {
		if _, err := gitIn(other, pin, args...); err != nil {
			w.t.Fatal(err)
		}
	}
	c, err := gitIn(other, pin, "rev-parse", "HEAD")
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.TrimSpace(c)
}

// r3PushToMain moves the remote's main one commit ahead from another clone
// named after name: edit changes that clone's working tree, and every
// change (additions, removals, renames) is committed. Returns the commit.
func r3PushToMain(w *world, name string, edit func(dir string)) string {
	w.t.Helper()
	other := r10FreshDir(w, "r3-elsewhere-"+name)
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	if _, err := gitIn(w.root, env, "clone", "-q", w.remote, other); err != nil {
		w.t.Fatal(err)
	}
	edit(other)
	pin := pinned(env, other)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "change on main: " + name}, {"push", "-q", "origin", "HEAD:refs/heads/main"}} {
		if _, err := gitIn(other, pin, args...); err != nil {
			w.t.Fatal(err)
		}
	}
	c, err := gitIn(other, pin, "rev-parse", "HEAD")
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.TrimSpace(c)
}

// r2PublicButNot makes release p.id public on its commit — the remote's
// tag on p.commit, immutable, the latest — and then spoils it with spoil:
// a release already public under the tag that is not the one he saw.
func r2PublicButNot(w *world, p *pdReady, spoil func(s *ghState, r *ghRelease)) {
	w.t.Helper()
	w.tagRemote(pdTag, p.commit)
	pdEditDraft(w, p.id, func(s *ghState, r *ghRelease) {
		r.Draft, r.Immutable, r.Latest = false, true, true
		r.Published = r.Created
		spoil(s, r)
	})
}

// pdEditDraft changes the fake's release id with edit.
func pdEditDraft(w *world, id int64, edit func(s *ghState, r *ghRelease)) {
	w.t.Helper()
	s := w.gh()
	for _, r := range s.Releases {
		if r.ID == id {
			edit(&s, r)
		}
	}
	w.saveGH(s)
}

// Intent 怎么做「`publish` 一趟：守门之外再核…」(each premise); 测什么「「他说「发」，AI 再按
// 一次」：没有该提交 `draft` 全绿的那一趟、全绿那一趟交出的草稿号不等于 `draft_id` 或不是现在那份
// 草稿、`sums` 与草稿的 `SHA256SUMS` 不符、草稿少一个或多一个文件 → 拒，零写调用」「远端已有指向
// 别处的 `v0.1.0` 标签 → 拒，零写」「这个提交与主干头之间 `.github/workflows/` 有差别 → 写之前
// 拒、说明原因；只差别的文件不在 `.github/workflows/` 下 → 照常公开」「三系统都必须过：…→ 汇总作业
// 红，`publish` 守门拒，零写调用」(a red draft run is no green one).
// Oracle: every row breaks one premise of pdMakeReady's state, so the code
// names the premise; a refusal leaves gh without a write, the
// releases as they were and no tag, and its --dry-run is refused first
// with the same code and exit code, also without a write; the control
// rows pass with the one publishing write. The tag_taken rows include a
// release already public on the commit that differs from what he saw — a
// file a byte off, one missing, one more, not immutable — which is not
// already_published.
//
//mingos:tier 2
func TestPublishDraftRefusesBeforeAnyWriteUnlessEveryPremiseHolds(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head, parent := base.seed.head, base.seed.base
	for _, row := range []struct {
		name  string
		setup func(w *world, p *pdReady)
		want  string // "": published
	}{
		{"every premise holds: published", func(*world, *pdReady) {}, ""},
		{"main moved on, nothing under .github/workflows/ changed: published", func(w *world, _ *pdReady) { w.pushFromElsewhere("notes") }, ""},
		{"no run of release.yml at all: no_green_draft", func(w *world, _ *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
		}, "no_green_draft"},
		{"only a red draft run (a smoke machine failed) handed the draft over: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: p.commit, Conclusion: "failure", DraftID: p.id})
		}, "no_green_draft"},
		{"the green draft run is of another commit: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: parent, Conclusion: "success", DraftID: p.id})
		}, "no_green_draft"},
		{"the green run is titled publish, not draft: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "publish", SHA: p.commit, Conclusion: "success", DraftID: p.id})
		}, "no_green_draft"},
		{"the green run is of another workflow file: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: p.commit, Conclusion: "success", DraftID: p.id, File: "other.yml"})
		}, "no_green_draft"},
		{"the green run was not dispatched by hand: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: p.commit, Conclusion: "success", DraftID: p.id, Event: "push"})
		}, "no_green_draft"},
		{"the green run's draft-id artifact has expired: no_green_draft", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: p.commit, Conclusion: "success", DraftID: p.id, Expired: true})
		}, "no_green_draft"},
		{"the green run handed over another draft id: draft_mismatch", func(w *world, p *pdReady) {
			s := w.gh()
			s.Runs = nil
			w.saveGH(s)
			w.releaseRun(actReleaseRun{Stage: "draft", SHA: p.commit, Conclusion: "success", DraftID: p.id + 7})
		}, "draft_mismatch"},
		{"draft N is gone and another draft of the tag is there: draft_mismatch", func(w *world, p *pdReady) {
			s := w.gh()
			s.Releases = slices.DeleteFunc(s.Releases, func(r *ghRelease) bool { return r.ID == p.id })
			w.saveGH(s)
			w.presetRelease(pdTag, p.commit, true, p.files)
		}, "draft_mismatch"},
		{"another draft of the tag beside draft N: draft_mismatch", func(w *world, p *pdReady) { w.presetRelease(pdTag, p.commit, true, p.files) }, "draft_mismatch"},
		{"draft N targets another commit: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) { r.Target = parent })
		}, "draft_mismatch"},
		{"draft N lacks a file: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) {
				r.Assets = slices.DeleteFunc(r.Assets, func(a *ghAsset) bool { return a.Name == "mingos-install_linux_arm64" })
			})
		}, "draft_mismatch"},
		{"draft N holds a file more: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(s *ghState, r *ghRelease) {
				extra := *r.Assets[0]
				s.NextID++
				extra.ID, extra.Name = s.NextID, "mingos_darwin_amd64"
				r.Assets = append(r.Assets, &extra)
			})
		}, "draft_mismatch"},
		{"a file's server fingerprint differs from its SHA256SUMS line: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) {
				for _, a := range r.Assets {
					if a.Name == "mingos_windows_amd64.exe" {
						a.Digest = "sha256:" + sha([]byte("other bytes"))
					}
				}
			})
		}, "draft_mismatch"},
		{"--sums is not the sha256 of the draft's SHA256SUMS: sums_mismatch", func(_ *world, p *pdReady) { p.sums = sha([]byte("the SHA256SUMS he did not see\n")) }, "sums_mismatch"},
		{"a workflow file changed between the commit and main's head: workflows_changed", func(w *world, _ *pdReady) {
			pdPushToMain(w, ".github/workflows/release.yml")
		}, "workflows_changed"},
		// Review r2 低2: what compare lists is not every change (the stand-in
		// copies GitHub: a rename is one entry with previous_filename; at
		// most 300 files, and only on the first page). A workflow file moved
		// out of .github/workflows/ counts by its old name; one past the
		// first 300 is not listed at all, so a comparison that may have left
		// files out proves no "no change" — both refused before any write.
		{"a workflow file of the commit renamed out of .github/workflows/ on main: workflows_changed", func(w *world, p *pdReady) {
			s := w.gh()
			s.Releases, s.Runs = nil, nil
			w.saveGH(s)
			c := r3PushToMain(w, "with-workflow", func(dir string) {
				w.write(filepath.Join(dir, ".github", "workflows", "release.yml"), "name: release\n")
			})
			*p = pdMakeReady(w, c)
			r3PushToMain(w, "workflow-renamed", func(dir string) {
				if err := os.Rename(filepath.Join(dir, ".github", "workflows", "release.yml"), filepath.Join(dir, "docs", "release.yml")); err != nil {
					w.t.Fatal(err)
				}
			})
		}, "workflows_changed"},
		{"a workflow file changed on main beyond the first 300 files compare lists: workflows_changed", func(w *world, _ *pdReady) {
			r3PushToMain(w, "past-300", func(dir string) {
				// "-bulk/…" sorts before ".github/…", so the workflow file
				// is the 302nd change, past what compare lists.
				for i := range 301 {
					w.write(filepath.Join(dir, "-bulk", fmt.Sprintf("n%03d.txt", i)), "bulk\n")
				}
				w.write(filepath.Join(dir, ".github", "workflows", "release.yml"), "name: release\n")
			})
		}, "workflows_changed"},
		{"the remote's tag names another commit: tag_taken", func(w *world, _ *pdReady) { w.tagRemote(pdTag, parent) }, "tag_taken"},
		// Review r1 中1 (the old TestPublishOfAReleaseAlreadyPublic): the tag
		// on this commit and the release public, but not as he saw it — not
		// already_published, and nothing written over it.
		{"the tag on the commit, the release public with a file a byte off: tag_taken", func(w *world, p *pdReady) {
			r2PublicButNot(w, p, func(_ *ghState, r *ghRelease) {
				for _, a := range r.Assets {
					if a.Name == "mingos_linux_amd64" {
						a.Digest = "sha256:" + sha([]byte("one byte off"))
					}
				}
			})
		}, "tag_taken"},
		{"the tag on the commit, the release public lacking a file: tag_taken", func(w *world, p *pdReady) {
			r2PublicButNot(w, p, func(_ *ghState, r *ghRelease) {
				r.Assets = slices.DeleteFunc(r.Assets, func(a *ghAsset) bool { return a.Name == "FORMAT" })
			})
		}, "tag_taken"},
		{"the tag on the commit, the release public holding a file more: tag_taken", func(w *world, p *pdReady) {
			r2PublicButNot(w, p, func(s *ghState, r *ghRelease) {
				extra := *r.Assets[0]
				s.NextID++
				extra.ID, extra.Name = s.NextID, "mingos_freebsd_amd64"
				r.Assets = append(r.Assets, &extra)
			})
		}, "tag_taken"},
		// Review r1 (code) 中1; intent 测什么「草稿少一个或多一个文件 → 拒」, 怎么做「草稿里的文件
		// 指纹没变」「文件等于 `SHA256SUMS`」: the ten files of a release are the
		// contract's, not whatever SHA256SUMS happens to list. A SHA256SUMS
		// that lists one file, or that cannot be read as one, proves nothing
		// about the other nine — even with --sums naming exactly it.
		{"the draft's SHA256SUMS lists only FORMAT, --sums matching it: draft_mismatch", func(w *world, p *pdReady) {
			*p = r12RemakeReady(w, p.commit, []byte(sha([]byte("1\n"))+"  FORMAT\n"))
		}, "draft_mismatch"},
		// Review r12 低1: nine lines, as many as a whole SHA256SUMS holds, one of
		// them naming a program the release has none of — counting lines is
		// not checking the files.
		{"the draft's SHA256SUMS has nine lines, one naming another program, --sums matching it: draft_mismatch", func(w *world, p *pdReady) {
			files := pdRelease(p.commit)
			sums := strings.Replace(string(files["SHA256SUMS"]), "  mingos_linux_amd64\n", "  mingos_linux_amd65\n", 1)
			if sums == string(files["SHA256SUMS"]) {
				w.t.Fatal("the sample SHA256SUMS has no line for mingos_linux_amd64")
			}
			*p = r12RemakeReady(w, p.commit, []byte(sums))
		}, "draft_mismatch"},
		{"the draft's SHA256SUMS is not a SHA256SUMS at all, --sums matching it: draft_mismatch", func(w *world, p *pdReady) {
			*p = r12RemakeReady(w, p.commit, []byte("not a list of fingerprints\n"))
		}, "draft_mismatch"},
		{"the tag on the commit, the release public and true to a SHA256SUMS that lists only FORMAT: tag_taken", func(w *world, p *pdReady) {
			*p = r12RemakeReady(w, p.commit, []byte(sha([]byte("1\n"))+"  FORMAT\n"))
			r2PublicButNot(w, p, func(*ghState, *ghRelease) {})
		}, "tag_taken"},
		// Review r2 of the code (中, 低1, 低2: the read-back after the call
		// judged things an immutable release can still change, and judged
		// them only after the call that cannot be taken back): what a
		// published release shows besides its four promised facts is checked
		// on the draft, before any write — the fixed template's name and notes
		// (怎么做「说明用固定模板」), not a prerelease (GitHub never marks one
		// latest, 怎么做「标成最新」).
		{"the draft is marked prerelease: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) { r.Prerelease = true })
		}, "draft_mismatch"},
		{"the draft's notes are not the fixed template: draft_mismatch", func(w *world, p *pdReady) {
			// One character off the template, tag and commit still in it
			// (review r19 低1): a judge that only looks for them passes it.
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) { r.Body = strings.Replace(r.Body, "workflow", "workfl0w", 1) })
		}, "draft_mismatch"},
		{"the draft's name is not the fixed template: draft_mismatch", func(w *world, p *pdReady) {
			pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) { r.Name = "v0.1.0 (edited)" })
		}, "draft_mismatch"},
		{"the tag on the commit, the release public but not immutable: tag_taken", func(w *world, p *pdReady) {
			r2PublicButNot(w, p, func(_ *ghState, r *ghRelease) { r.Immutable = false })
		}, "tag_taken"},
		// Review r6 拿不准 (the tester's ruling): a release public, immutable,
		// whole and true to its own SHA256SUMS — but not the SHA256SUMS he
		// saw (--sums): another build went out, not already_published.
		{"the tag on the commit, the release public and whole but not the SHA256SUMS he saw: tag_taken", func(w *world, p *pdReady) {
			r2PublicButNot(w, p, func(*ghState, *ghRelease) {})
			p.sums = sha([]byte("the SHA256SUMS of another build"))
		}, "tag_taken"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			env := append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote)
			_, _ = gitIn(w.root, env, "update-ref", "-d", "refs/tags/"+pdTag)
			p := pdMakeReady(w, head)
			row.setup(w, &p)
			before := mustJSON(w.gh().Releases)
			tagBefore := w.remoteRefs()["refs/tags/"+pdTag]
			dryCode := -1
			if row.want != "" {
				// 开发标准「3.7」「预览判出执行会失败的，报出与执行相同的错误与退出码」(review
				// r1 中3; the old publish's sameRefusal): the preview of a run
				// that will be refused is refused the same way, with no write.
				dry := w.run(w.runnerEnv(w.mainHead()), p.args("--dry-run")...)
				dry.errorObject(t, row.want)
				w.noWrites()
				pdCleanCalls(w, dry)
				dryCode = dry.code
			}
			n := len(w.calls())
			res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
			if row.want != "" && res.code != dryCode {
				t.Errorf("--dry-run exited %d, --yes %d; a preview of a refused run exits as the run does", dryCode, res.code)
			}
			if row.want == "" {
				if str(t, res.ok(t), "outcome") != "published" {
					t.Errorf("outcome %s; want published", res.one(t)["outcome"])
				}
				pdOnePublishingWrite(w, n)
				pdPublicAsReady(w, p)
			} else {
				obj := res.errorObject(t, row.want)
				w.noWrites()
				if got := mustJSON(w.gh().Releases); got != before {
					t.Errorf("the releases changed on a refusal:\nbefore %s\nafter  %s", before, got)
				}
				if got := w.remoteRefs()["refs/tags/"+pdTag]; got != tagBefore {
					t.Errorf("the remote's tag moved on a refusal: %q, was %q", got, tagBefore)
				}
				// A file compare never listed cannot be named (the row past
				// 300); every other workflows_changed row names it.
				if row.want == "workflows_changed" && !strings.Contains(row.name, "beyond the first 300") && !strings.Contains(string(obj["details"]), ".github/workflows/release.yml") {
					t.Errorf("details %s; want the workflow files that differ listed", obj["details"])
				}
			}
			pdCleanCalls(w, res)
		})
	}
}

// Intent 测什么「「他说「发」…」：远端…已有且对着一份已公开、指向这个提交的发布 → 只读核对、报本已
// 达成」「公开调用回话丢失 → 按读回定结局（已公开 / 仍是草稿 / 读不回）；再跑 → 本已达成、零写」
// 「开「发布后不可改」：公开后读回 `immutable=true`」; 替身「读回丢失」; the old publish's
// TestPublishOutcomeFollowsTheReleaseReadBack…, TestPublishOfAReleaseAlreadyPublic,
// TestPublishTagsTheNamedCommitEvenIfMainMovesAtTheLastMoment.
// Oracle: the fault the fake plays on the publishing call and the outcome
// the release read back then implies — published (the reply lost with
// HTTP 502 or a connection reset, or another commit landing on main inside
// the call: the tag still on the commit), publish_incomplete (refused
// before it took effect: still a draft), publish_indeterminate (no read
// after it answers), published_mismatch with immutable among
// details.differences (the setting off). In every row the run made exactly
// that one write; where it ended published, the same command again exits
// 0 with already_published and no write.
//
//mingos:tier 2
func TestPublishDraftTakesItsOutcomeFromTheReleaseReadBackAfterThePublishingCall(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	for _, row := range []struct {
		name  string
		fault func(s *ghState)
		want  string // "published" or an error code
	}{
		{"nothing goes wrong: published, then already_published", func(*ghState) {}, "published"},
		{"the reply is lost with HTTP 502 after the call took effect: published, then already_published", func(s *ghState) { s.Faults.LosePublishReply = "502" }, "published"},
		{"the connection is reset after the call took effect: published, then already_published", func(s *ghState) { s.Faults.LosePublishReply = "reset" }, "published"},
		{"another commit lands on main inside the call: the tag on the commit, published", func(s *ghState) { s.Faults.AdvanceMain = true }, "published"},
		{"the call is refused before it takes effect: publish_incomplete", func(s *ghState) { s.Faults.LosePublishReply = "refused" }, "publish_incomplete"},
		{"every read fails after the call: publish_indeterminate", func(s *ghState) { s.Faults.ReadsFailAfterPublish = "502" }, "publish_indeterminate"},
		{"immutable releases are off: published_mismatch naming immutable", func(s *ghState) { s.ImmutableReleases = false }, "published_mismatch"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			env := append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote)
			_, _ = gitIn(w.root, env, "update-ref", "-d", "refs/tags/"+pdTag)
			p := pdMakeReady(w, head)
			s := w.gh()
			row.fault(&s)
			w.saveGH(s)
			n := len(w.calls())
			res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
			if c := len(writes(w.calls()[n:])); c != 1 {
				t.Errorf("the run made %d write calls; want exactly the publishing one, and nothing after it", c)
			}
			switch row.want {
			case "published":
				if str(t, res.ok(t), "outcome") != "published" {
					t.Errorf("outcome %s; want published", res.one(t)["outcome"])
				}
				pdPublicAsReady(w, p)
				s := w.gh()
				s.Faults = ghFaults{}
				w.saveGH(s)
				n = len(w.calls())
				again := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
				if str(t, again.ok(t), "outcome") != "already_published" {
					t.Errorf("the second run's outcome %s; want already_published", again.one(t)["outcome"])
				}
				if ws := writes(w.calls()[n:]); len(ws) != 0 {
					t.Errorf("the second run wrote %v; want only reads", ws)
				}
				pdCleanCalls(w, again)
				// Review r5 低1: «本已达成» is read off the public release itself
				// (spec: the tag on a public, immutable release of the commit
				// whose files are SHA256SUMS — no draft run asked for). A day
				// later the draft run's artifact is gone, and main may have
				// changed a workflow file since: both kinds of run, preview and
				// real, still report already_published and write nothing.
				later := w.gh()
				later.Runs = nil
				w.saveGH(later)
				r3PushToMain(w, "workflow-after-publishing", func(dir string) {
					w.write(filepath.Join(dir, ".github", "workflows", "later.yml"), "name: later\n")
				})
				for _, mode := range []string{"--dry-run", "--yes"} {
					n = len(w.calls())
					late := w.run(w.runnerEnv(w.mainHead()), p.args(mode)...)
					if str(t, late.ok(t), "outcome") != "already_published" {
						t.Errorf("%s with the draft run gone and a workflow changed on main: outcome %s; want already_published", mode, late.one(t)["outcome"])
					}
					if ws := writes(w.calls()[n:]); len(ws) != 0 {
						t.Errorf("%s with the draft run gone wrote %v; want only reads", mode, ws)
					}
					pdCleanCalls(w, late)
				}
			case "publish_incomplete":
				res.errorObject(t, row.want)
				if r := pdReleaseByID(w, p.id); r == nil || !r.Draft {
					t.Errorf("release %d is not a draft any more; the refused call took no effect", p.id)
				}
			case "published_mismatch":
				obj := res.errorObject(t, row.want)
				// Review r1 中2: the list of differences names immutable — a
				// details carrying the whole release read back (its
				// "immutable": false key) would pass a search of the text.
				diffs := field[[]json.RawMessage](t, field[map[string]json.RawMessage](t, obj, "details"), "differences")
				named := false
				for _, d := range diffs {
					var s string
					if json.Unmarshal(d, &s) == nil && (s == "immutable" || strings.HasPrefix(s, "immutable ")) {
						named = true
					}
				}
				if !named {
					t.Errorf("details.differences %s; want an entry naming immutable (the string \"immutable\", or one starting \"immutable \")", diffs)
				}
			default:
				res.errorObject(t, row.want)
			}
			pdCleanCalls(w, res)
		})
	}
}

// Intent 他要什么「v0.1.0」「`mingos-release publish` 报用法错」(测什么「①本机 `go tool
// mingos-release publish` 退役、代码删掉」); the commands after it are the tester's contract.
// Oracle: publish <commit> --dry-run exits 2 with usage and no gh call;
// --help's commands are exactly build, guard, draft, publish-draft.
//
//mingos:tier 2
func TestPublishIsRetiredAndTheCommandsAreBuildGuardDraftAndPublishDraft(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	w.run(w.env(), "publish", w.seed.head, "--dry-run").errorObject(t, "usage")
	w.run(w.env(), "publish", w.seed.head, "--yes").errorObject(t, "usage")
	if cs := w.calls(); len(cs) != 0 {
		t.Errorf("the retired publish called gh: %v", cs)
	}
	var got []string
	for _, c := range field[[]struct {
		Name string `json:"name"`
	}](t, toolHelp(t), "commands") {
		got = append(got, c.Name)
	}
	slices.Sort(got)
	if want := []string{"build", "draft", "guard", "publish-draft"}; !slices.Equal(got, want) {
		t.Errorf("--help lists the commands %q; want %q", got, want)
	}
}

// r12RemakeReady clears the fake's releases and runs and readies them again
// as pdMakeReady does, but with sums as the draft's SHA256SUMS (and --sums
// its fingerprint): every other file of the release as pdRelease makes it.
func r12RemakeReady(w *world, commit string, sums []byte) pdReady {
	w.t.Helper()
	s := w.gh()
	s.Releases, s.Runs = nil, nil
	w.saveGH(s)
	files := pdRelease(commit)
	files["SHA256SUMS"] = sums
	w.presetRelease(pdTag, commit, true, files)
	rs := w.gh().releasesFor(pdTag)
	r := rs[len(rs)-1]
	w.releaseRun(actReleaseRun{Stage: "draft", SHA: commit, Conclusion: "success", DraftID: r.ID})
	w.setImmutableReleases(true)
	return pdReady{commit: commit, id: r.ID, files: files, sums: sha(sums), name: r.Name, body: r.Body}
}
