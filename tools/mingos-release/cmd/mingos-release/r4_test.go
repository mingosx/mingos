//go:build linux || (unix && releasetests)

package main

// What review r3 found the stand-in world tidier than a hosted runner
// (intent 2026-12-18「发 v0.1.0」): a rerun of failed jobs that another
// account started, the one-commit checkout actions/checkout leaves by
// default, and the two ways the gate forces the real release.yml to hand
// the tool its inputs (the word list on standard input, --from relative to
// the working directory).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// r4ShallowCommands run, on a hosted runner, in a checkout of one commit:
// their jobs check out with actions/checkout's default fetch-depth, 1
// ("default: 1", action.yml of the checkout pinned in ci.yml). The build's
// job checks out the whole history (intent 怎么做「只读权限地检出（完整历史）」),
// so build keeps the main checkout.
var r4ShallowCommands = []string{"guard", "draft", "publish-draft"}

// r4RunnerCheckout is a checkout of sha shaped like actions/checkout's
// default: that one commit, no history, branch main on it, origin the
// remote. A sha the remote does not hold (a row naming a commit nobody
// has) gives a checkout of the remote's main instead.
func (w *world) r4RunnerCheckout(sha string) string {
	w.t.Helper()
	dir, err := os.MkdirTemp(w.root, "runner-")
	if err != nil {
		w.t.Fatal(err)
	}
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	// file:// so that --depth is honoured for a local remote (git ignores
	// it for a plain path).
	if _, err := gitIn(w.root, env, "clone", "-q", "--depth", "1", "file://"+w.remote, dir); err != nil {
		w.t.Fatal(err)
	}
	remote := append(env[:len(env):len(env)], "GIT_DIR="+w.remote)
	if held, _ := gitIn(w.root, remote, "rev-parse", "-q", "--verify", sha+"^{commit}"); held == "" || held == w.mainHead() {
		return dir
	}
	in := pinned(env, dir)
	if _, err := gitIn(dir, in, "fetch", "-q", "--depth", "1", "origin", "+"+sha+":refs/remotes/origin/main"); err != nil {
		w.t.Fatal(err)
	}
	if _, err := gitIn(dir, in, "checkout", "-q", "-B", "main", "refs/remotes/origin/main"); err != nil {
		w.t.Fatal(err)
	}
	return dir
}

// Review r3 中2; intent 怎么做「`commit` 在主干上」「这个提交与现在的主干头之间
// `.github/workflows/` 没有差别」「（期间主干可以动，只要没改工作流文件）」: on a hosted
// runner the guard's and the publish job's checkout holds the run's one
// commit, so whether the commit he saw is on main, and what changed since,
// can only be read from GitHub. The world the guard, draft and
// publish-draft tests run the tool in is that shallow, and this test is
// the proof.
// Oracle: git's own readings — in the runner's checkout of main's head
// after main moved one commit on, is-shallow-repository says true, HEAD has
// one commit of history, and asking git whether the commit before is an
// ancestor of HEAD fails (git does not have that commit); the control: in
// the full main checkout, fetched, the same question answers yes.
//
//mingos:tier 2
func TestTheRunnersCheckoutHoldsOneCommitSoOnlyGitHubCanTellWhatIsOnMain(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	before := w.mainHead()
	after := w.pushFromElsewhere("moved-on.md")
	dir := w.r4RunnerCheckout(after)
	env := pinned(goEnv(filepath.Join(w.root, "gitonly-home")), dir)
	if got, err := gitIn(dir, env, "rev-parse", "--is-shallow-repository"); err != nil || got != "true" {
		t.Errorf("the runner's checkout: is-shallow-repository %q, %v; want true", got, err)
	}
	if got, err := gitIn(dir, env, "rev-parse", "HEAD"); err != nil || got != after {
		t.Errorf("the runner's checkout is at %q, %v; want main's head %s", got, err, after)
	}
	if got, err := gitIn(dir, env, "rev-list", "--count", "HEAD"); err != nil || got != "1" {
		t.Errorf("the runner's checkout holds %q commits of history, %v; want 1", got, err)
	}
	if _, err := gitIn(dir, env, "merge-base", "--is-ancestor", before, "HEAD"); err == nil {
		t.Errorf("in the runner's checkout git could tell %s is an ancestor of main's head; a shallow checkout cannot", before)
	}
	full := pinned(goEnv(filepath.Join(w.root, "gitonly-home")), w.local)
	if _, err := gitIn(w.local, full, "fetch", "-q", "origin"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(w.local, full, "merge-base", "--is-ancestor", before, "origin/main"); err != nil {
		t.Errorf("control: in the full checkout git cannot tell %s is an ancestor of main: %v", before, err)
	}
}

// Review r3 中1; intent 怎么做「这次运行的发起人（`github.triggering_actor`，重跑算按重跑的
// 人）是工作室机器号」「托管 macOS 排不上：只重跑那个作业」; 测什么「两趟运行与全部重跑的发起
// 人，没有一个是他本人的号」. A rerun of failed jobs runs those and the jobs
// needing them only: the guard, which had succeeded, does not run again,
// so draft and publish-draft hold the triggering actor to the machine
// account themselves (the tester's contract).
// Oracle: with GITHUB_TRIGGERING_ACTOR another account (GITHUB_ACTOR still
// the machine account, as in a rerun), draft and publish-draft exit with
// wrong_actor and make no write call; the controls — the same command
// lines with the machine account — succeed.
//
//mingos:tier 2
func TestDraftAndPublishDraftRefuseARunAnotherAccountTriggered(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	// The actor another account, empty, or not set at all (review r4 低2;
	// guard has the same three rows): none is the machine account.
	actors := []struct {
		name  string
		extra []string
	}{
		{"another account", []string{"GITHUB_TRIGGERING_ACTOR=" + personalLogin}},
		{"empty", []string{"GITHUB_TRIGGERING_ACTOR="}},
		{"not set", []string{"GITHUB_TRIGGERING_ACTOR"}},
	}
	t.Run("draft", func(t *testing.T) {
		w := actFresh(base, t)
		dir := pdWriteDir(w, "release-actor", pdRelease(head))
		for _, a := range actors {
			n := len(w.calls())
			res := w.run(w.runnerEnv(head, a.extra...), pdDraftArgs(head, dir)...)
			res.errorObject(t, "wrong_actor")
			if ws := writes(w.calls()[n:]); len(ws) != 0 {
				t.Errorf("draft, triggering actor %s, wrote %v; want no write", a.name, ws)
			}
			if rs := w.gh().releasesFor(pdTag); len(rs) != 0 {
				t.Errorf("draft, triggering actor %s, left %d releases of %s; want none", a.name, len(rs), pdTag)
			}
			w.noRunTokenIn(res)
		}
		ok := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
		ok.ok(t)
		pdOneDraft(w)
	})
	t.Run("publish-draft", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		for _, a := range actors {
			for _, mode := range []string{"--dry-run", "--yes"} {
				n := len(w.calls())
				res := w.run(w.runnerEnv(w.mainHead(), a.extra...), p.args(mode)...)
				res.errorObject(t, "wrong_actor")
				if ws := writes(w.calls()[n:]); len(ws) != 0 {
					t.Errorf("publish-draft %s, triggering actor %s, wrote %v; want no write", mode, a.name, ws)
				}
				w.noRunTokenIn(res)
			}
		}
		if r := pdReleaseByID(w, p.id); r == nil || !r.Draft {
			t.Fatalf("release %d is no longer a draft after the refusals", p.id)
		}
		n := len(w.calls())
		w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...).ok(t)
		pdOnePublishingWrite(w, n)
		pdPublicAsReady(w, p)
	})
}

// Review r3 中1; intent 测什么「没有该提交 `draft` 全绿的那一趟…→ 拒，零写调用」「两趟运行与
// 全部重跑的发起人，没有一个是他本人的号」. The draft run that ends green
// after another account reran its failed smoke is not the run he may
// publish from: one attempt of it was not the machine account's.
// Oracle: the fake's run of release.yml titled "draft <commit>", whose
// first attempt (the machine account's) failed and whose second (another
// account's) succeeded and handed over the draft's id — publish-draft
// --dry-run and --yes both exit with no_green_draft and no write; the
// control, the second attempt the machine account's, publishes.
//
//mingos:tier 2
func TestPublishDraftTakesNoDraftRunOneAttemptOfWhichAnotherAccountTriggered(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	ready := func(w *world, attempts []r4Attempt) pdReady {
		files := pdRelease(head)
		w.presetRelease(pdTag, head, true, files)
		rs := w.gh().releasesFor(pdTag)
		r := rs[len(rs)-1]
		w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, DraftID: r.ID, Attempts: attempts})
		w.setImmutableReleases(true)
		return pdReady{commit: head, id: r.ID, files: files, sums: sha(files["SHA256SUMS"]), name: r.Name, body: r.Body}
	}
	m, o := machineLogin, personalLogin
	rows := []struct {
		name     string
		attempts []r4Attempt
	}{
		// Each row: the run's last attempt is green; one attempt before or
		// at the end was another account's. An implementation that reads only
		// the run's own triggering_actor (the last attempt's) passes the
		// first row and not the second (review r4 中2).
		{"the last rerun another account's", []r4Attempt{{Actor: m, Conclusion: "failure"}, {Actor: o, Conclusion: "success"}}},
	}
	// Review r4 中2, r5 低2 (the third report of this place): of a run of
	// three attempts, the last green, each position in turn another
	// account's — first, middle, last. Reading only the last attempt, or
	// starting from the second, passes some rows and not all.
	for i, pos := range []string{"first", "middle", "last"} {
		at := []r4Attempt{{Actor: m, Conclusion: "failure"}, {Actor: m, Conclusion: "failure"}, {Actor: m, Conclusion: "success"}}
		at[i].Actor = o
		rows = append(rows, struct {
			name     string
			attempts []r4Attempt
		}{"of three attempts the " + pos + " another account's", at})
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			w := actFresh(base, t)
			p := ready(w, row.attempts)
			for _, mode := range []string{"--dry-run", "--yes"} {
				n := len(w.calls())
				res := w.run(w.runnerEnv(w.mainHead()), p.args(mode)...)
				res.errorObject(t, "no_green_draft")
				if ws := writes(w.calls()[n:]); len(ws) != 0 {
					t.Errorf("publish-draft %s from a run another account reran wrote %v; want no write", mode, ws)
				}
				pdCleanCalls(w, res)
			}
		})
	}
	t.Run("control: every rerun the machine account's", func(t *testing.T) {
		w := actFresh(base, t)
		p := ready(w, []r4Attempt{{Actor: m, Conclusion: "failure"}, {Actor: m, Conclusion: "failure"}, {Actor: m, Conclusion: "success"}})
		n := len(w.calls())
		res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		res.ok(t)
		pdOnePublishingWrite(w, n)
		pdPublicAsReady(w, p)
		pdCleanCalls(w, res)
	})
}

// Review r3 中3; the gate (release_workflow_test.go) lets the real
// release.yml give the build its word list only one way: the secret in the
// build step's env, MINGOS_FORBIDDEN_WORDS_FILE=/dev/stdin and the list on
// standard input (bash's here-string). Intent 测什么「词表 secret 空着 → 拒；有
// 程序含词表里的词或家目录路径 → 停在出证明、建草稿之前，日志里不出现那个词」.
// This row and TestReleaseToolBrokenPipeAndAnUnattendedStdinDoNotChangeTheResult
// (a stdin left open and never written: build does not wait) both hold:
// the tool reads standard input only when the list's variable names it.
// Oracle: with the list written into a pipe and closed, and the variable
// /dev/stdin, build --out of the clean commit exits 0 with the release in
// the directory; of the tainted commit it exits with forbidden_content —
// the list was read, its words found; no word of the list in the output
// (every run's check).
//
//mingos:tier 2
func TestBuildReadsTheWordListFromStandardInputWhenItsVariableNamesDevStdin(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		variant string
		want    string // "": builds
	}{{"plain", ""}, {"tainted", "forbidden_content"}} {
		t.Run(row.variant, func(t *testing.T) {
			w := newWorld(t, row.variant)
			r, wr, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = r.Close() })
			if _, err := wr.WriteString(fakeWords); err != nil {
				t.Fatal(err)
			}
			_ = wr.Close()
			out := filepath.Join(w.root, "runner-temp", "release")
			res := w.runWith(runOpts{stdin: r}, w.env(wordsVar+"=/dev/stdin"), "build", w.seed.head, "--out", out)
			if row.want != "" {
				obj := res.errorObject(t, row.want)
				// The list was read: a finding names a line of the list, not
				// only a path (most tainted programs hold a home path alone;
				// review r6 低2).
				var d struct {
					Findings []struct {
						Lines []int `json:"list_lines"`
					} `json:"findings"`
				}
				if err := json.Unmarshal(obj["details"], &d); err != nil {
					t.Fatalf("details %s: %v", obj["details"], err)
				}
				lines := 0
				for _, f := range d.Findings {
					lines += len(f.Lines)
				}
				if lines == 0 {
					t.Errorf("with the list on standard input no finding names a line of the list (details %s); the list was not read", obj["details"])
				}
				return
			}
			res.ok(t)
			if n := names(dirFiles(t, out)); !strings.Contains(strings.Join(n, " "), "FORMAT") || len(n) != len(wantNames) {
				t.Errorf("build with the list on standard input left %q in --out; want %q", n, wantNames)
			}
		})
	}
}

// Review r3 中3; the gate's sample release.yml downloads the run's artifact
// into the workspace and hands draft --from release, relative to the
// working directory (intent 怎么做「作业之间传文件用运行内部的产物」).
// Oracle: in the runner's checkout, with the release written to ./release,
// draft --from release exits 0 and the one draft holds the ten files with
// the server's fingerprints those of the bytes given.
//
//mingos:tier 2
func TestDraftTakesItsReleaseDirectoryRelativeToTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	files := pdRelease(head)
	env := w.runnerEnv(head)
	for n, d := range files {
		w.write(filepath.Join(w.cwd, "release", n), string(d))
	}
	res := w.run(env, "draft", "--commit", head, "--tag", pdTag, "--from", "release")
	res.ok(t)
	pdDraftHolds(w, pdOneDraft(w), files)
	pdNeverPublished(w)
	pdCleanCalls(w, res)
}

// Review r6 低3; intent 怎么做「有一趟该提交的 `draft` 全绿、它交出的草稿号等于 `draft_id` 且就是现在
// 那份草稿」: one green run is enough, not the latest one. A later draft
// run of the same commit that went red before it reached the draft (at the
// guard, say) leaves his draft as it was; publishing it is right.
// Oracle: the fake's state of pdMakeReady (a green draft run handing over
// N, the draft N) plus a newer red draft run of the same commit with no
// artifact — publish-draft --yes publishes N with one write; a red newer
// run that is the only one (control) is no_green_draft.
//
//mingos:tier 2
func TestPublishDraftTakesAnOlderGreenDraftRunWhenANewerOneWentRed(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	t.Run("an older green run, a newer red one", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "failure"})
		n := len(w.calls())
		res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		res.ok(t)
		pdOnePublishingWrite(w, n)
		pdPublicAsReady(w, p)
		pdCleanCalls(w, res)
	})
	t.Run("control: only the red run", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		s := w.gh()
		s.Runs = nil
		w.saveGH(s)
		w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "failure", DraftID: p.id})
		n := len(w.calls())
		res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		res.errorObject(t, "no_green_draft")
		if ws := writes(w.calls()[n:]); len(ws) != 0 {
			t.Errorf("publish-draft with only a red draft run wrote %v; want no write", ws)
		}
	})
}

// Review r7 高1; intent 测什么「全绿那一趟交出的草稿号不等于 `draft_id` 或不是现在那份草稿 → 拒，零写
// 调用」, 不许弄坏「macOS、Linux、Windows 的冒烟任何一台红，都不摆给他、不发」. The draft
// to publish is the one a green run handed over — not one a red run made
// after an older green run of the same commit (that newer run deleted the
// green one's draft first). Comparing the draft's id with every run,
// green or red, would publish a draft whose smoke failed.
// Oracle: an older green draft run that handed over M (its draft since
// deleted), a newer red one that made N — the current draft, as he would
// be shown — with or without handing N over: publish-draft --draft-id N,
// --dry-run and --yes, exits with draft_mismatch and writes nothing; the
// draft N stays a draft.
//
//mingos:tier 2
func TestPublishDraftRefusesADraftARedRunMadeAfterAnOlderGreenOne(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	for _, handed := range []bool{true, false} {
		name := "the red run handed N over"
		if !handed {
			name = "the red run handed nothing over"
		}
		t.Run(name, func(t *testing.T) {
			w := actFresh(base, t)
			p := pdMakeReady(w, head) // the draft N, and a green run handing N over
			s := w.gh()
			for _, run := range s.Runs {
				for _, a := range run.Artifacts {
					a.Files = map[string]string{actDraftIDFile: fmt.Sprintf("%d\n", p.id+1000)} // the green run's own draft M, gone
				}
			}
			w.saveGH(s)
			red := actReleaseRun{Stage: "draft", SHA: head, Conclusion: "failure"}
			if handed {
				red.DraftID = p.id
			}
			w.releaseRun(red)
			for _, mode := range []string{"--dry-run", "--yes"} {
				n := len(w.calls())
				res := w.run(w.runnerEnv(w.mainHead()), p.args(mode)...)
				res.errorObject(t, "draft_mismatch")
				if ws := writes(w.calls()[n:]); len(ws) != 0 {
					t.Errorf("publish-draft %s of the red run's draft wrote %v; want no write", mode, ws)
				}
			}
			if r := pdReleaseByID(w, p.id); r == nil || !r.Draft {
				t.Errorf("release %d is no longer a draft", p.id)
			}
		})
	}
}

// Review r8 低3 and 拿不准1; intent 怎么做「有一趟该提交的 `draft` 全绿、它交出的草稿号等于
// `draft_id` 且就是现在那份草稿」. Two green runs of the commit, the newer one
// having made the current draft: that one is the run he saw, and its draft
// is published (taking only the oldest green run would refuse it for
// ever). A green run titled "draft <commit>" that ran on another branch
// than main (with that branch's workflow file) is no draft run of main.
// Oracle: publish-draft --yes publishes N in the first row with one write;
// in the second, the only green run is on another branch → no_green_draft,
// no write.
//
//mingos:tier 2
func TestPublishDraftTakesTheGreenRunThatMadeTheCurrentDraftOnMainOnly(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	t.Run("two green runs, the newer one made the current draft", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		s := w.gh()
		for _, run := range s.Runs {
			for _, a := range run.Artifacts {
				a.Files = map[string]string{actDraftIDFile: fmt.Sprintf("%d\n", p.id+1000)} // the older run's draft, gone
			}
		}
		w.saveGH(s)
		w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "success", DraftID: p.id})
		n := len(w.calls())
		res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		res.ok(t)
		pdOnePublishingWrite(w, n)
		pdPublicAsReady(w, p)
	})
	t.Run("the only green run ran on another branch: no_green_draft", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		s := w.gh()
		for _, run := range s.Runs {
			run.HeadBranch = "side"
		}
		w.saveGH(s)
		for _, mode := range []string{"--dry-run", "--yes"} {
			n := len(w.calls())
			res := w.run(w.runnerEnv(w.mainHead()), p.args(mode)...)
			res.errorObject(t, "no_green_draft")
			if ws := writes(w.calls()[n:]); len(ws) != 0 {
				t.Errorf("publish-draft %s with the green run on another branch wrote %v; want no write", mode, ws)
			}
		}
	})
}

// Review r19 中1; intent 怎么做「一个作业用 Go 子命令建草稿…交出草稿号」「`publish` 一趟：…Go
// 子命令发一次公开调用」: the draft one command writes is the draft the other
// takes — written by draft, judged by publish-draft (its template, its
// files), with nothing preset in between. A drift between the two (a
// trailing newline the writer drops and the judge wants) would refuse
// every real draft.
// Oracle: on the fake GitHub, draft --commit … --from <the release> exits 0
// with draft_id N; with a green draft run of the commit handing N over and
// immutable releases on, publish-draft --sums <sha256 of the release's
// SHA256SUMS> --draft-id N exits 0 with outcome published under --dry-run
// (no write) and then --yes (one write).
//
//mingos:tier 2
func TestPublishDraftPublishesTheDraftThatDraftWrote(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	files := pdRelease(head)
	dir := pdWriteDir(w, "release-end-to-end", files)
	made := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...).ok(t)
	id := field[int64](t, made, "draft_id")
	w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "success", DraftID: id})
	w.setImmutableReleases(true)
	p := pdReady{commit: head, id: id, files: files, sums: sha(files["SHA256SUMS"])}
	n := len(w.calls())
	dry := w.run(w.runnerEnv(w.mainHead()), p.args("--dry-run")...)
	if str(t, dry.ok(t), "outcome") != "published" {
		t.Errorf("publish-draft --dry-run of the draft draft wrote: outcome %s; want published", dry.one(t)["outcome"])
	}
	if ws := writes(w.calls()[n:]); len(ws) != 0 {
		t.Errorf("--dry-run wrote %v", ws)
	}
	n = len(w.calls())
	res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
	if str(t, res.ok(t), "outcome") != "published" {
		t.Errorf("publish-draft --yes of the draft draft wrote: outcome %s; want published", res.one(t)["outcome"])
	}
	pdOnePublishingWrite(w, n)
}

// Review r19 中2; the tester's ruling on review r2 of the code (中, 低1, 低2):
// the outcome of publishing is the four facts an immutable release can no
// longer put right — no longer a draft, immutable, the tag on the commit,
// the files the contract's ten as SHA256SUMS says (怎么做「结局只凭读回定（不再
// 是草稿、immutable=true、标签指向那个提交、文件等于 `SHA256SUMS`）」); the title, the
// notes, prerelease and latest stay editable and are reported, not judged.
// Oracle: (1) with an older public release there, the call takes effect
// and right after it someone renames the release and makes the older one
// the latest again (the fake's after_publish_edit):
// outcome published, the output's title the new one and latest false; (2)
// a release already published that was then renamed, re-noted and marked
// prerelease: the same command again is already_published with no write.
//
//mingos:tier 2
func TestPublishDraftJudgesPublishingByTheFourFactsAloneAndReportsTheRest(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head := base.seed.head
	t.Run("renamed and not the latest right after the call: published, reported", func(t *testing.T) {
		w := actFresh(base, t)
		w.presetRelease("v0.0.9", base.seed.base, false, map[string][]byte{"a.txt": []byte("an older release")})
		p := pdMakeReady(w, head)
		s := w.gh()
		s.Faults.AfterPublishEdit = "v0.1.0 renamed by hand"
		w.saveGH(s)
		n := len(w.calls())
		res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		obj := res.ok(t)
		if str(t, obj, "outcome") != "published" {
			t.Errorf("outcome %s; want published", obj["outcome"])
		}
		if got := str(t, obj, "title"); got != "v0.1.0 renamed by hand" {
			t.Errorf("the output's title %q; want the one read back, %q", got, "v0.1.0 renamed by hand")
		}
		if got := string(obj["latest"]); got != "false" {
			t.Errorf("the output's latest %s; want false, as read back", got)
		}
		if got, want := str(t, obj, "notes"), "notes changed after publishing: v0.1.0 renamed by hand\n"; got != want {
			t.Errorf("the output's notes %q; want the ones read back, %q", got, want)
		}
		pdOnePublishingWrite(w, n)
	})
	t.Run("published, then renamed, re-noted and marked prerelease: already_published", func(t *testing.T) {
		w := actFresh(base, t)
		p := pdMakeReady(w, head)
		w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...).ok(t)
		pdEditDraft(w, p.id, func(_ *ghState, r *ghRelease) {
			r.Name, r.Body, r.Prerelease, r.Latest = "v0.1.0 (renamed)", "notes changed after", true, false
		})
		n := len(w.calls())
		again := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
		obj := again.ok(t)
		if str(t, obj, "outcome") != "already_published" {
			t.Errorf("outcome %s; want already_published", obj["outcome"])
		}
		// What it reports is what it read back (review r20 低).
		if got := str(t, obj, "title"); got != "v0.1.0 (renamed)" {
			t.Errorf("the output's title %q; want the one read back", got)
		}
		if got := str(t, obj, "notes"); got != "notes changed after" {
			t.Errorf("the output's notes %q; want the ones read back", got)
		}
		if got := string(obj["prerelease"]); got != "true" {
			t.Errorf("the output's prerelease %s; want true, as read back", got)
		}
		if ws := writes(w.calls()[n:]); len(ws) != 0 {
			t.Errorf("the second run wrote %v; want only reads", ws)
		}
	})
}

// Review r3 of the code, 中1; intent 怎么做「结局只凭读回定（…标签指向那个提交…）」,
// 回不了头「发出去的程序坏了只能修好发 v0.1.1」: a tag not read back right after
// the call is no proof the release is wrong — GitHub's documentation does
// not say the tag is there by the time the call answers. Reported as a
// mismatch, it sends the main session to ship v0.1.1 over a good v0.1.0.
// Oracle: the fake's tag_lag — the call takes effect, the tag is not in
// the repository when read back: outcome publish_indeterminate (the run
// cannot tell), exactly the one write; then, the tag there (put by the
// test), the same command again: already_published, no write.
//
//mingos:tier 2
func TestPublishDraftWhoseTagIsNotThereYetIsIndeterminateAndARerunSettlesIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	p := pdMakeReady(w, head)
	s := w.gh()
	s.Faults.TagLag = true
	w.saveGH(s)
	n := len(w.calls())
	res := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
	res.errorObject(t, "publish_indeterminate")
	pdOnePublishingWrite(w, n)
	s = w.gh()
	s.Faults.TagLag = false
	w.saveGH(s)
	w.tagRemote(pdTag, head)
	n = len(w.calls())
	again := w.run(w.runnerEnv(w.mainHead()), p.args("--yes")...)
	if str(t, again.ok(t), "outcome") != "already_published" {
		t.Errorf("the rerun's outcome %s; want already_published", again.one(t)["outcome"])
	}
	if ws := writes(w.calls()[n:]); len(ws) != 0 {
		t.Errorf("the rerun wrote %v; want only reads", ws)
	}
}

// Review r3 of the code, 低1; intent 怎么做「建草稿…说明用固定模板，交出草稿号」, 不许弄坏
// 「没有三系统全过的那份草稿，公开那一步一个写调用都不做」: the draft its run hands over
// is one the publishing step will take. A draft whose notes GitHub stored
// otherwise than the template (a trailing newline dropped) would pass all
// four machines and then be refused after he says 发 — every draft run
// again the same; so draft reads its name and notes back and refuses then.
// Oracle: the fake's store_body_trimmed — draft exits with
// draft_unverified and nothing is made public; the control (no fault) is
// TestDraftCreatesOneDraft….
//
//mingos:tier 2
func TestDraftWhoseNotesGitHubStoredOtherwiseIsRefusedAsUnverified(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	head := w.seed.head
	dir := pdWriteDir(w, "release-trimmed", pdRelease(head))
	s := w.gh()
	s.Faults.StoreBodyTrimmed = true
	w.saveGH(s)
	res := w.run(w.runnerEnv(head), pdDraftArgs(head, dir)...)
	res.errorObject(t, "draft_unverified")
	for _, c := range w.calls() {
		if pdPublishes(c) {
			t.Errorf("a call made the draft public: %q", c.Args)
		}
	}
}
