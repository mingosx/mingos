//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// dirty gives the main checkout a change to a tracked file and an
// untracked file, as a working day leaves it.
func (w *world) dirty() {
	w.t.Helper()
	w.write(filepath.Join(w.local, "docs", "release-notes-draft.txt"), "edited, not committed\n")
	w.write(filepath.Join(w.local, "scratch.txt"), "not tracked\n")
}

// Intent 测什么「只发『本地主干等于远端主干、判决过』的那个提交」:「本地领先、落后、分叉，提交不是主干头……没给词表 →
// 各自拒绝，假 `gh` 收到零个写调用」; 「用工作室机器号的令牌（经环境变量给，不经参数）」:「没给令牌 → 前提缺失，零写调用」;
// 怎么做「publish 先核本地主干等于远端主干、提交就是主干头」; 开发标准「3.7」(a preview that can tell
// the run would fail reports the same error and exit code — the dry run is
// what he nods to).
// Oracle: each row breaks one premise and keeps the others: local main one
// commit ahead of the remote; the remote one commit ahead, pushed from
// another clone the main checkout never fetched (so a tool trusting its
// stale origin/main sees them equal); both; the commit named is main's
// parent; the checkout stands on another branch one commit past main and
// that commit is named (a tool taking HEAD for main's head lets it
// through); no MINGOS_FORBIDDEN_WORDS_FILE; neither GH_TOKEN nor
// GITHUB_TOKEN; only GITHUB_TOKEN (the contract names GH_TOKEN; on his
// machine another variable may hold another account's token); GH_TOKEN
// empty; GH_TOKEN a valid token of another account ([裁] 2026-12-16 17:04:
// the token's account must be the studio's machine account, checked
// before any write; details login and want name the two) — while gh has a
// login stored, his own
// account, through which a call without a token goes (so a tool asking gh
// whether it is logged in, or waiting for gh to fail, would publish as
// him). Each is refused with its code and the same exit code by --dry-run
// and by --yes — main_out_of_sync with details local and remote naming the
// two true shas — gh receives no write call (nor one the stand-in does not
// know) and the remote's refs are as before. The last row keeps every
// premise and names head by a 12-digit short sha: it publishes, converged
// on head — the tag on head, created from the full sha (the positive
// control).
//
//mingos:tier 2
func TestPublishRefusesWhenAPremiseDoesNotHold(t *testing.T) {
	type row struct {
		name  string
		setup func(w *world) (commit string, env []string, local, remote string)
		code  string
	}
	rows := []row{
		{"local main ahead of the remote", func(w *world) (string, []string, string, string) {
			c := w.commitIn(w.local, "ahead.txt", "a local commit not pushed")
			return c, w.env(), c, w.seed.head
		}, "main_out_of_sync"},
		{"local main behind the remote", func(w *world) (string, []string, string, string) {
			r := w.pushFromElsewhere("behind.txt")
			return w.seed.head, w.env(), w.seed.head, r
		}, "main_out_of_sync"},
		{"local main and the remote diverged", func(w *world) (string, []string, string, string) {
			r := w.pushFromElsewhere("theirs.txt")
			c := w.commitIn(w.local, "ours.txt", "ours, not pushed")
			return c, w.env(), c, r
		}, "main_out_of_sync"},
		{"the commit is not main's head", func(w *world) (string, []string, string, string) {
			return w.seed.base, w.env(), "", ""
		}, "not_main_head"},
		{"the checkout is on another branch, past main", func(w *world) (string, []string, string, string) {
			if _, err := gitIn(w.local, pinned(goEnv(filepath.Join(w.root, "gitonly-home")), w.local), "checkout", "-q", "-b", "feature"); err != nil {
				t.Fatal(err)
			}
			return w.commitIn(w.local, "feature.txt", "work on a branch"), w.env(), "", ""
		}, "not_main_head"},
		{"no word list", func(w *world) (string, []string, string, string) {
			return w.seed.head, w.env(wordsVar), "", ""
		}, "no_word_list"},
		{"no token", func(w *world) (string, []string, string, string) {
			return w.seed.head, w.env(tokenVar, "GITHUB_TOKEN"), "", ""
		}, "no_token"},
		{"only GITHUB_TOKEN, not GH_TOKEN", func(w *world) (string, []string, string, string) {
			return w.seed.head, w.env(tokenVar, "GITHUB_TOKEN="+w.token), "", ""
		}, "no_token"},
		{"the token belongs to another account", func(w *world) (string, []string, string, string) {
			return w.seed.head, w.env(tokenVar + "=" + w.otherToken), personalLogin, machineLogin
		}, "wrong_account"},
		{"an empty token", func(w *world) (string, []string, string, string) {
			return w.seed.head, w.env(tokenVar+"=", "GITHUB_TOKEN"), "", ""
		}, "no_token"},
		{"every premise holds (the commit named by a short sha)", func(w *world) (string, []string, string, string) {
			return w.seed.head[:12], w.env(), "", ""
		}, ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			commit, env, local, remote := r.setup(w)
			refs := w.remoteRefs()
			if r.code == "" {
				w.run(env, "publish", commit, "--yes").ok(t)
				w.noUnsupported(w.calls())
				w.converged("plain", "v0.1.0", w.seed.head)
				return
			}
			var results []result
			for _, mode := range []string{"--dry-run", "--yes"} {
				res := w.run(env, "publish", commit, mode)
				results = append(results, res)
				obj := res.errorObject(t, r.code)
				if r.code == "wrong_account" {
					d := field[map[string]json.RawMessage](t, obj, "details")
					if l, want := str(t, d, "login"), str(t, d, "want"); l != local || want != remote {
						t.Errorf("%s: details login %q, want %q; want login %s, want %s", mode, l, want, local, remote)
					}
				}
				if r.code == "main_out_of_sync" {
					d := field[map[string]json.RawMessage](t, obj, "details")
					if l, r := str(t, d, "local"), str(t, d, "remote"); l != local || r != remote {
						t.Errorf("%s: details local %q, remote %q; want local %s, remote %s", mode, l, r, local, remote)
					}
				}
			}
			sameRefusal(t, results[0], results[1])
			w.noWrites()
			sameMap(t, "the remote's refs", refs, w.remoteRefs())
		})
	}
}

// sameRefusal: a dry run that can tell the run would fail exits with the
// same code as the run (开发标准「3.7」).
func sameRefusal(t *testing.T, dry, yes result) {
	t.Helper()
	if dry.code != yes.code {
		t.Errorf("--dry-run exited %d, --yes %d: the same refusal must exit the same", dry.code, yes.code)
	}
}

// Intent 测什么「只发『本地主干等于远端主干、判决过』的那个提交」:「判决不过……→ 各自拒绝，假 `gh` 收到零个写调用」;
// 怎么做「在临时克隆里经 `go tool mingos-test verdict <提交>` 认判决」.
// Oracle: the fixture's own test fails in variant red, so the real verdict
// does not pass; publish (every other premise holding) is refused with
// verdict_failed, by --dry-run and by --yes; gh receives no write call,
// the remote's refs are as before. Its control is the last row of the
// premise table.
//
//mingos:tier 2
func TestPublishRefusesACommitWhoseVerdictDoesNotPass(t *testing.T) {
	w := newWorld(t, "red")
	refs := w.remoteRefs()
	dry := w.run(w.env(), "publish", w.seed.head, "--dry-run")
	dry.errorObject(t, "verdict_failed")
	yes := w.run(w.env(), "publish", w.seed.head, "--yes")
	yes.errorObject(t, "verdict_failed")
	sameRefusal(t, dry, yes)
	w.noWrites()
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
}

// Intent 测什么「真发之前给他看的就是它」:「`--dry-run` 列出提交、标签、文件名、大小、指纹、说明全文，假 `gh` 零写调用」;
// 「发布说明（不许带 @账号）」:「说明里没有 `@` 与词表里的词」; 「标签是 `v<版本>`」; 怎么做「发布说明由工具照固定模板
// 写（版本、提交、未签名的早期版本声明、指向 README）」「`--dry-run` ……零写入」.
// Oracle: the listing names the nine files, each program the harness's
// own build of head, SHA256SUMS that of a build of head by the tool (run
// after the dry run); the tag is v0.1.0, the version constant of the
// fixture; the notes hold the tag, head's full sha and README, and
// neither "@" nor a word of the list in any case — though head's author is
// quillfeather and its message says "@quillfeather"; gh receives no write
// call; the remote's refs, the fake GitHub's state, the main checkout and
// the fixed release directory (absent before) are as before.
//
//mingos:tier 2
func TestPublishDryRunListsWhatItWouldUploadAndWritesNothing(t *testing.T) {
	w := newWorld(t, "plain")
	refs, checkout, gh := w.remoteRefs(), w.tree(w.local), w.gh()

	obj := w.run(w.env(), "publish", w.seed.head, "--dry-run").ok(t)
	if !field[bool](t, obj, "dry_run") {
		t.Errorf("dry_run is not true: %s", obj["dry_run"])
	}
	if c := str(t, obj, "commit"); c != w.seed.head {
		t.Errorf("commit %s; want head %s", c, w.seed.head)
	}
	if tag := str(t, obj, "tag"); tag != "v0.1.0" {
		t.Errorf("tag %s; want v0.1.0", tag)
	}
	checkNotes(t, str(t, obj, "notes"), "v0.1.0", w.seed.head)

	w.noWrites()
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
	if after := w.gh(); mustJSON(after.Releases) != mustJSON(gh.Releases) {
		t.Errorf("--dry-run changed the fake GitHub's releases: %s", mustJSON(after.Releases))
	}
	if exists(w.releaseDir()) {
		t.Fatalf("--dry-run wrote the fixed release directory %s", w.releaseDir())
	}

	sums := w.releaseFiles(w.seed.head)[sumsName]
	checkListing(t, "--dry-run's listing", files(t, obj), "plain", w.seed.head, sums)
}

// checkNotes holds the release notes to the intent's template and to the
// public-repo rule (他要什么「发布说明（不许带 @账号）……不出现能指到他本人的字样」).
func checkNotes(t *testing.T, notes, tag, commit string) {
	t.Helper()
	for _, want := range []string{tag, commit, "README"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes do not hold %q:\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "@") {
		t.Errorf("the notes hold an @:\n%s", notes)
	}
	for _, word := range []string{"quillfeather", "zorbwick"} {
		if strings.Contains(strings.ToLower(notes), word) {
			t.Errorf("the notes hold a word of the list (%s):\n%s", word, notes)
		}
	}
}

// checkPage holds what a release shows on the public page besides its
// notes to the same rule: the title holds neither "@" nor a word of the
// list (head's message says "@quillfeather"; a title made from it is
// caught); it is not a prerelease (GitHub never makes a prerelease the
// latest, so releases/latest/download would not reach it — 怎么做「全对才公开并标成
// 最新」).
func checkPage(t *testing.T, r *ghRelease) {
	t.Helper()
	if strings.Contains(r.Name, "@") {
		t.Errorf("the release's title holds an @: %q", r.Name)
	}
	for _, word := range []string{"quillfeather", "zorbwick"} {
		if strings.Contains(strings.ToLower(r.Name), word) {
			t.Errorf("the release's title holds a word of the list (%s): %q", word, r.Name)
		}
	}
	if r.Prerelease {
		t.Errorf("the release is a prerelease, which GitHub never makes the latest")
	}
}

// Intent 测什么「标签是 `v<版本>`，版本只读代码里的常量」:「标签等于 `v` 加版本常量……跑前跑后仓库源码不变」;
// 怎么做「工具不改源码（改版本是一次普通提交）」.
// Oracle: the version is the one the named commit carries, whatever the
// main checkout holds — in variant v020 the constants read 0.2.0 (plain's
// read 0.1.0, whose dry run says v0.1.0): the dry run's tag is v0.2.0;
// in plain, with the main checkout's working files changed (not
// committed) to read 0.9.0, the tag is v0.1.0; in plain, with the main
// checkout standing on a branch whose one commit (past main) changes them
// to 0.9.0 — HEAD is not main, main is the remote's — the tag is v0.1.0
// (the commit is named by full sha in one row, as "main" in another, by a
// 12-digit short sha in a third: the output's commit is head's full sha
// each time). The notes hold the tag and head's full sha, the main
// checkout is as before.
//
//mingos:tier 2
func TestPublishTagFollowsTheVersionConstant(t *testing.T) {
	for _, row := range []struct {
		name, variant, uncommitted string
		branch                     bool
		named                      func(w *world) string
		want                       string
	}{
		{"v020", "v020", "", false, func(w *world) string { return w.seed.head }, "v0.2.0"},
		{"uncommitted 0.9.0", "plain", "0.9.0", false, func(w *world) string { return w.seed.head }, "v0.1.0"},
		{"on a branch committing 0.9.0, named main", "plain", "0.9.0", true, func(w *world) string { return "main" }, "v0.1.0"},
		{"named by a short sha", "plain", "", false, func(w *world) string { return w.seed.head[:12] }, "v0.1.0"},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, row.variant)
			if row.branch {
				if _, err := gitIn(w.local, pinned(goEnv(filepath.Join(w.root, "gitonly-home")), w.local), "checkout", "-q", "-b", "bump"); err != nil {
					t.Fatal(err)
				}
			}
			if row.uncommitted != "" {
				n := 0
				for rel, data := range shared.files {
					if strings.HasSuffix(rel, ".go") && bytes.Contains(data, []byte(`"0.1.0"`)) &&
						(strings.HasPrefix(rel, "root/") || strings.HasPrefix(rel, "install/") || strings.HasPrefix(rel, "shared/")) {
						w.write(filepath.Join(w.local, filepath.FromSlash(rel)), string(bytes.ReplaceAll(data, []byte(`"0.1.0"`), []byte(`"`+row.uncommitted+`"`))))
						n++
					}
				}
				if n == 0 {
					t.Fatalf(`no Go source holds "0.1.0" to change in the main checkout`)
				}
			}
			if row.branch {
				env := pinned(goEnv(filepath.Join(w.root, "gitonly-home")), w.local)
				for _, args := range [][]string{{"add", "-u"}, {"commit", "-q", "-m", "bump the version on a branch"}} {
					if _, err := gitIn(w.local, env, args...); err != nil {
						t.Fatal(err)
					}
				}
			}
			checkout := w.tree(w.local)
			obj := w.run(w.env(), "publish", row.named(w), "--dry-run").ok(t)
			if c := str(t, obj, "commit"); c != w.seed.head {
				t.Errorf("commit %s; want head's full sha %s", c, w.seed.head)
			}
			if tag := str(t, obj, "tag"); tag != row.want {
				t.Errorf("tag %s; want %s", tag, row.want)
			}
			checkNotes(t, str(t, obj, "notes"), row.want, w.seed.head)
			sameMap(t, "the main checkout", checkout, w.tree(w.local))
		})
	}
}

// Intent 测什么「真发之前给他看的就是它」:「既没带 `--yes` 也没带 `--dry-run`、无人在场 → 拒绝并写明要加什么」;
// 怎么做「`publish <提交> --dry-run|--yes`……真发要 `--yes`」; 开发标准「3.7」(a destructive
// operation run by nobody needs an explicit --yes; missing it fails and
// says what to add).
// Oracle: stdin /dev/null, stdout a pipe — publish with neither flag is
// refused with confirmation_required, its hint names --yes, gh receives no
// write call; both flags at once is a usage error.
//
//mingos:tier 2
func TestPublishWithoutDryRunOrYesRefusesWhenNobodyIsThere(t *testing.T) {
	w := newWorld(t, "plain")
	refs := w.remoteRefs()
	obj := w.run(w.env(), "publish", w.seed.head).errorObject(t, "confirmation_required")
	if h := str(t, obj, "hint"); !strings.Contains(h, "--yes") {
		t.Errorf("the hint does not name --yes: %q", h)
	}
	w.run(w.env(), "publish", w.seed.head, "--dry-run", "--yes").errorObject(t, "usage")
	w.noWrites()
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
}

// draftFlag says whether a call creating a release asks for a draft.
func draftFlag(c ghCall) bool {
	for _, a := range c.Args {
		if a == "--draft" || a == "-d" || a == "--draft=true" || a == "draft=true" {
			return true
		}
	}
	return false
}

func publishes(c ghCall) bool {
	return (c.Op == "edit" || c.Op == "api update") && slices.ContainsFunc(c.Args, func(a string) bool {
		return a == "--draft=false" || a == "draft=false"
	})
}

// isAsset says whether an argument names one of a release's files.
func isAsset(a string) bool {
	return slices.Contains(wantNames, filepath.Base(strings.SplitN(a, "#", 2)[0]))
}

func addsAssets(c ghCall) bool {
	return c.Op == "upload" || (c.Op == "create" && slices.ContainsFunc(c.Args, isAsset))
}

// sequenceProblems reads one publish's gh calls against the intent's order
// (测什么「调用顺序是建草稿 → 上传 → 核 → 公开」): the token's account is read (gh api user or
// gh auth status, with the environment's token) before the first write;
// the first write creates the release as a draft; a call makes it public (edit --draft=false, or PATCH with
// draft=false); every asset-adding or release-creating call comes before
// it; a successful read comes after the last asset-adding call and before
// it. It returns what does not hold.
func sequenceProblems(calls []ghCall) []string {
	var out []string
	ws := writes(calls)
	if len(ws) == 0 {
		return []string{"no write call to gh"}
	}
	if p := accountReadFirst(calls); p != "" {
		out = append(out, p)
	}
	if first := ws[0]; !(first.Op == "create" || first.Op == "api create") || !draftFlag(first) {
		out = append(out, fmt.Sprintf("the first write is %q; want the release created as a draft", first.Args))
	}
	pub := slices.IndexFunc(calls, publishes)
	if pub < 0 {
		return append(out, "no call made the draft public (edit --draft=false or PATCH draft=false)")
	}
	lastAdd := -1
	for i, c := range calls {
		if addsAssets(c) || c.Op == "create" || c.Op == "api create" {
			if i > pub {
				out = append(out, fmt.Sprintf("call %d (%q) adds to or creates a release after it was made public", i, c.Args))
			}
			if addsAssets(c) && i < pub {
				lastAdd = i
			}
		}
	}
	if lastAdd < 0 {
		return append(out, "no asset was added before the release was made public")
	}
	if !slices.ContainsFunc(calls[lastAdd+1:pub], func(c ghCall) bool {
		return !c.Write && c.Exit == 0 && c.Op != "version" && !readsAccount(c) && c.Op != "auth status"
	}) {
		out = append(out, fmt.Sprintf("no read of the release between the last upload (call %d) and publishing (call %d): the server's fingerprints were not checked", lastAdd, pub))
	}
	return out
}

// Intent 测什么「先建草稿发布、传完逐个核服务端的指纹，全对才公开」:「调用顺序是建草稿 → 上传 → 核 → 公开」; 「真发之前
// 给他看的就是它」; 「发布说明（不许带 @账号）」:「没用 `--generate-notes`」; 「用工作室机器号的令牌（经环境变量给，不经参数）」:
// 「进程参数里看不到令牌」; 「在临时克隆里编齐」; 怎么做「全对才公开并标成最新」「标签是 `v<版本>`」.
// Oracle: the main checkout is dirty (a verdict run there would refuse
// it). After a dry run, publish --yes reports published; gh's call log
// shows the intent's order (sequenceProblems); gh accepted the token on
// every write (it came by the environment), no gh or git argument holds it
// (git seen through the shim), no call asks for generated notes. The fake
// GitHub then holds one release for v0.1.0: public and the latest, its
// assets exactly the dry run's listing — the nine files, each program the
// harness's own build of head — its notes the dry run's; the remote's tag
// v0.1.0 names head, remote main is unmoved, the main checkout as before.
//
//mingos:tier 2
func TestPublishCreatesADraftUploadsChecksThenPublishes(t *testing.T) {
	w := newWorld(t, "plain")
	w.dirty()
	checkout := w.tree(w.local)
	refs := w.remoteRefs()

	dry := w.run(w.env(), "publish", w.seed.head, "--dry-run").ok(t)
	start := len(w.calls())
	obj := w.run(w.env(), "publish", w.seed.head, "--yes").ok(t)
	if o := str(t, obj, "outcome"); o != "published" {
		t.Errorf("outcome %q; want published", o)
	}
	if tag := str(t, obj, "tag"); tag != "v0.1.0" {
		t.Errorf("tag %s; want v0.1.0", tag)
	}

	calls := w.calls()[start:]
	w.noUnsupported(calls)
	for _, p := range sequenceProblems(calls) {
		t.Error(p)
	}
	w.tokenOnEveryWrite()
	for _, c := range calls {
		if slices.ContainsFunc(c.Args, func(a string) bool {
			return strings.Contains(a, "generate-notes") || strings.Contains(a, "generate_release_notes")
		}) {
			t.Errorf("gh was asked to generate notes: %q", c.Args)
		}
	}
	w.noTokenInArgs()

	rels := w.gh().releasesFor("v0.1.0")
	if len(rels) != 1 {
		t.Fatalf("the fake GitHub holds %d releases for v0.1.0; want one", len(rels))
	}
	r := rels[0]
	if r.Draft || !r.Latest {
		t.Errorf("the release is draft=%v, latest=%v; want public and the latest", r.Draft, r.Latest)
	}
	got := assetsOf(r)
	checkListing(t, "the release's assets", got, "plain", w.seed.head, w.storedAsset(r, sumsName))
	if l := files(t, dry); !slices.Equal(l, got) {
		t.Errorf("the dry run listed\n%v\nwhat was uploaded is\n%v", l, got)
	}
	if notes := str(t, dry, "notes"); r.Body != notes {
		t.Errorf("the release's notes\n%s\nare not the dry run's\n%s", r.Body, notes)
	}
	checkNotes(t, r.Body, "v0.1.0", w.seed.head)
	checkPage(t, r)

	after := w.remoteRefs()
	if after["refs/tags/v0.1.0"] != w.seed.head {
		t.Errorf("the remote's tag v0.1.0 names %q; want head %s", after["refs/tags/v0.1.0"], w.seed.head)
	}
	if after["refs/heads/main"] != refs["refs/heads/main"] {
		t.Errorf("remote main moved: %s → %s", refs["refs/heads/main"], after["refs/heads/main"])
	}
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
}

// storedAsset is the bytes the fake GitHub keeps for a release's asset.
func (w *world) storedAsset(r *ghRelease, name string) []byte {
	w.t.Helper()
	for _, a := range r.Assets {
		if a.Name == name {
			return w.storedBytes(a)
		}
	}
	w.t.Errorf("the release holds no %s", name)
	return nil
}

// Intent 测什么「产物里出现词表里的词（假词表）→ 拒绝发布」.
// Oracle: every program of variant tainted keeps what no product may hold
// (zORBwick among them); publish (every
// premise holding, the verdict passing) is refused with forbidden_content
// by --dry-run and by --yes with the same exit code, gh receives no write
// call and the remote's refs are as before (no tag pushed first). Its
// control is the premise table's last row.
//
//mingos:tier 2
func TestPublishRefusesProductsHoldingAListedWord(t *testing.T) {
	w := newWorld(t, "tainted")
	refs := w.remoteRefs()
	dry := w.run(w.env(), "publish", w.seed.head, "--dry-run")
	dry.errorObject(t, "forbidden_content")
	yes := w.run(w.env(), "publish", w.seed.head, "--yes")
	yes.errorObject(t, "forbidden_content")
	sameRefusal(t, dry, yes)
	w.noWrites()
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
}

// stoppedAtDraft: after a failed publish the release is a draft only, no
// call of that run made it public, and the remote holds no tag (a tag
// pushed is public, 他要什么「推一个标签是对外的」).
func (w *world) stoppedAtDraft(tag string, calls []ghCall) {
	w.t.Helper()
	rels := w.gh().releasesFor(tag)
	if len(rels) == 0 {
		w.t.Errorf("no draft is left for %s: want the run to stop at the draft", tag)
	}
	for _, r := range rels {
		if !r.Draft {
			w.t.Errorf("a release for %s is public after a failed publish", tag)
		}
	}
	if slices.ContainsFunc(calls, publishes) {
		w.t.Errorf("a failed publish called gh to make the release public")
	}
	if c, ok := w.remoteRefs()["refs/tags/"+tag]; ok {
		w.t.Errorf("the remote holds tag %s (→ %s) after a failed publish", tag, c)
	}
}

// notPublished: after a refusal nothing for tag is public, no call made a
// release public, and the remote holds no tag; a draft may be left or not.
func (w *world) notPublished(tag string, calls []ghCall) {
	w.t.Helper()
	for _, r := range w.gh().releasesFor(tag) {
		if !r.Draft {
			w.t.Errorf("a release for %s is public after a refusal", tag)
		}
	}
	if slices.ContainsFunc(calls, publishes) {
		w.t.Errorf("a refused publish called gh to make a release public")
	}
	if c, ok := w.remoteRefs()["refs/tags/"+tag]; ok {
		w.t.Errorf("the remote holds tag %s (→ %s) after a refusal", tag, c)
	}
}

// converged: the rerun published one release for tag, public and the
// latest, holding exactly the release of commit, its notes naming commit,
// the remote's tag on commit; every write of every run so far came with
// the environment's token, which no argument holds; once public, nothing
// took it down.
func (w *world) converged(variant, tag, commit string) {
	w.t.Helper()
	w.releaseIs(variant, tag, commit)
	w.tokenOnEveryWrite()
	for _, p := range publicStaysPublic(w.calls(), false) {
		w.t.Error(p)
	}
}

// releaseIs is converged without the token checks: the release, its tag
// and its assets.
func (w *world) releaseIs(variant, tag, commit string) {
	w.t.Helper()
	rels := w.gh().releasesFor(tag)
	if len(rels) != 1 {
		w.t.Fatalf("the fake GitHub holds %d releases for %s; want one", len(rels), tag)
	}
	r := rels[0]
	if r.Draft || !r.Latest {
		w.t.Errorf("the release is draft=%v, latest=%v; want public and the latest", r.Draft, r.Latest)
	}
	checkListing(w.t, "the release's assets", assetsOf(r), variant, commit, w.storedAsset(r, sumsName))
	for _, a := range r.Assets {
		if "sha256:"+sha(w.storedBytes(a)) != a.Digest || a.State != "uploaded" {
			w.t.Errorf("asset %s: state %s, stored bytes not its digest", a.Name, a.State)
		}
	}
	checkNotes(w.t, r.Body, tag, commit)
	checkPage(w.t, r)
	if c := w.remoteRefs()["refs/tags/"+tag]; c != commit {
		w.t.Errorf("the remote's tag %s names %q; want %s", tag, c, commit)
	}
}

// Intent 测什么「先建草稿发布、传完逐个核服务端的指纹，全对才公开」:「某个指纹不符……→ 不公开、停在草稿、报出；重跑收敛到公开」.
// Oracle: per row the fake GitHub, once, stores a program with its last
// byte changed (the server's digest then differs from what was built),
// stores SHA256SUMS so changed (the file a user checks the others with),
// or reports a program's digest as null (the schema allows it; nothing
// vouches for that file then). publish --yes reports publish_incomplete;
// the release is a draft, no call made it public, the remote holds no
// tag. Run again: published, converged on head.
//
//mingos:tier 2
func TestPublishStopsAtTheDraftWhenAServerFingerprintIsWrongAndARerunFinishes(t *testing.T) {
	for _, row := range []struct {
		name  string
		fault func(*ghFaults)
	}{
		{"a program's digest differs", func(f *ghFaults) { f.Corrupt = []string{"mingos_linux_amd64"} }},
		{"SHA256SUMS's digest differs", func(f *ghFaults) { f.Corrupt = []string{sumsName} }},
		{"a program's digest is null", func(f *ghFaults) { f.NullDigest = []string{"mingos-install_darwin_arm64"} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			s := w.gh()
			row.fault(&s.Faults)
			w.saveGH(s)

			w.run(w.env(), "publish", w.seed.head, "--yes").errorObject(t, "publish_incomplete")
			w.noUnsupported(w.calls())
			w.stoppedAtDraft("v0.1.0", w.calls())

			obj := w.run(w.env(), "publish", w.seed.head, "--yes").ok(t)
			if o := str(t, obj, "outcome"); o != "published" {
				t.Errorf("the rerun's outcome is %q; want published", o)
			}
			w.converged("plain", "v0.1.0", w.seed.head)
		})
	}
}

// Intent 测什么「先建草稿发布……全对才公开」:「上传中断 → 不公开、停在草稿、报出；重跑收敛到公开」; 怎么做「重跑收敛：草稿
// 里已传对的认下」.
// Oracle: the fake GitHub fails the fourth upload with HTTP 502, leaving
// an empty asset in state "starter" (as GitHub's documentation says an
// upstream failure may): publish --yes reports publish_incomplete and
// stops at the draft; a dry run over that draft makes no write call. The
// second run meets a server that stores every
// file it uploads with its last byte changed: it too reports
// publish_incomplete and makes nothing public (the check holds on the
// rerun path as well). The third run publishes, converged on head. Neither
// rerun uploads an asset the draft already held with the right
// fingerprint after the first run.
//
//mingos:tier 2
func TestPublishStopsAtTheDraftWhenAnUploadFailsAndRerunsCheckAndFinishWhatIsMissing(t *testing.T) {
	w := newWorld(t, "plain")
	s := w.gh()
	three := 3
	s.Faults.FailUploadAfter = &three
	w.saveGH(s)

	w.run(w.env(), "publish", w.seed.head, "--yes").errorObject(t, "publish_incomplete")
	w.noUnsupported(w.calls())
	w.stoppedAtDraft("v0.1.0", w.calls())
	want := map[string]string{}
	for _, f := range reference(t, "plain", w.seed.head) {
		want[f.Name] = "sha256:" + f.SHA256
	}
	var right []string
	for _, r := range w.gh().releasesFor("v0.1.0") {
		for _, a := range r.Assets {
			if a.State == "uploaded" && a.Digest == want[a.Name] {
				right = append(right, a.Name)
			}
		}
	}
	if len(right) == 0 {
		t.Fatalf("the interrupted run left no program uploaded right; the fault fires on the fourth upload")
	}

	before := len(w.calls())
	w.run(w.env(), "publish", w.seed.head, "--dry-run").ok(t)
	if ws := writes(w.calls()[before:]); len(ws) != 0 {
		t.Errorf("--dry-run over the interrupted run's draft made write calls to gh: %v", ws)
	}

	second := len(w.calls())
	s = w.gh()
	s.Faults.Corrupt = slices.Clone(wantNames)
	w.saveGH(s)
	w.run(w.env(), "publish", w.seed.head, "--yes").errorObject(t, "publish_incomplete")
	w.stoppedAtDraft("v0.1.0", w.calls()[second:])

	s = w.gh()
	s.Faults.Corrupt = nil
	w.saveGH(s)
	obj := w.run(w.env(), "publish", w.seed.head, "--yes").ok(t)
	if o := str(t, obj, "outcome"); o != "published" {
		t.Errorf("the third run's outcome is %q; want published", o)
	}
	w.converged("plain", "v0.1.0", w.seed.head)
	for _, c := range w.calls()[second:] {
		if !addsAssets(c) {
			continue
		}
		for _, a := range c.Args {
			name := filepath.Base(strings.SplitN(a, "#", 2)[0])
			if isAsset(a) && slices.Contains(right, name) {
				t.Errorf("a rerun uploaded %s again, which the draft already held right: %q", name, c.Args)
			}
		}
	}
}

// Intent 怎么做「重跑收敛：草稿里已传对的认下」 against 「只发……的那个提交」 and 他要什么「往公开仓的发布页上公开一版、
// 推一个标签是对外的——发出去就可能被人下载……删掉也收不干净」: a draft left for the same tag by an
// earlier run of another commit (the version constant unchanged) is not
// this commit's draft.
// Oracle: the fake GitHub holds a draft v0.1.0 targeting base, holding
// three of base's programs and base's notes; publish --yes of head either
// publishes head — one release for v0.1.0, converged on head: the tag on
// head, the programs head's, the notes naming head — or is refused with
// stale_draft, nothing of it made public and no tag in the remote; in the second
// case the dry run run first reports stale_draft too (what he nods to
// tells the truth), in the first it lists the release; either way the dry
// run makes no write call with the draft there. Any other end is red.
//
//mingos:tier 2
func TestPublishOfADraftLeftByAnotherCommitEndsOnTheNamedCommitOrRefuses(t *testing.T) {
	w := newWorld(t, "plain")
	old := referenceFiles(t, "plain", w.seed.base)
	w.presetRelease("v0.1.0", w.seed.base, true, map[string][]byte{
		"mingos_darwin_arm64":         old["mingos_darwin_arm64"],
		"mingos_linux_amd64":          old["mingos_linux_amd64"],
		"mingos-install_darwin_arm64": old["mingos-install_darwin_arm64"],
	})
	before := len(w.calls())
	dry := w.run(w.env(), "publish", w.seed.head, "--dry-run")
	start := len(w.calls())
	if ws := writes(w.calls()[before:start]); len(ws) != 0 {
		t.Errorf("--dry-run with a draft left made write calls to gh: %v", ws)
	}
	r := w.run(w.env(), "publish", w.seed.head, "--yes")
	w.noUnsupported(w.calls())
	if r.code != 0 {
		r.errorObject(t, "stale_draft")
		dry.errorObject(t, "stale_draft")
		sameRefusal(t, dry, r)
		w.notPublished("v0.1.0", w.calls()[start:])
		return
	}
	dry.ok(t)
	r.ok(t)
	w.converged("plain", "v0.1.0", w.seed.head)
	rel := w.gh().releasesFor("v0.1.0")[0]
	checkListing(t, "the dry run's listing over another commit's draft", files(t, dry.one(t)), "plain", w.seed.head, w.storedAsset(rel, sumsName))
}

// Intent 他要什么「只发『本地主干等于远端主干、判决过』的那个提交」「推一个标签是对外的——发出去就可能被人下载……删掉
// 也收不干净」: between the tool's last look at main and the moment the
// release is made public, another session may push to main; the tag
// GitHub creates on publishing follows the release's target, the default
// branch when none is named. No re-check closes that window; naming the
// commit does.
// Oracle: the fake GitHub moves the remote's main one commit on inside the
// call that makes the release public, before it creates the tag; publish
// --yes of "main" (the name, resolved to head at the start) publishes with
// the tag on head — converged on head. The
// tag on the moved main is red. (A main moved before the tool looks is the
// premise table's case.)
//
//mingos:tier 2
func TestPublishTagsTheNamedCommitEvenIfMainMovesAtTheLastMoment(t *testing.T) {
	w := newWorld(t, "plain")
	s := w.gh()
	s.Faults.AdvanceMain = true
	w.saveGH(s)
	r := w.run(w.env(), "publish", "main", "--yes")
	w.noUnsupported(w.calls())
	r.ok(t)
	if moved := w.remoteRefs()["refs/heads/main"]; moved == w.seed.head {
		t.Fatalf("the remote's main did not move: the fault did not fire (no release was made public)")
	}
	w.converged("plain", "v0.1.0", w.seed.head)
}

// Intent 测什么「先建草稿发布……全对才公开」「已公开且全对 → 本已达成」 and 开发标准「1.2」「3.2」(the
// outcome rests on evidence — what the server holds, not what a call said;
// a result not known is reported as not known): the call that makes the
// release public may fail after taking effect, or before; GitHub's reads
// may then fail. The tool reads the release back after that call and
// takes the outcome from the read back alone (harness header); whether it
// tries the call again in between is its own choice.
// Oracle, judged on what the fake GitHub holds after the run:
//   - reads failing after the publishing call (HTTP 502; a connection
//     reset) → publish_indeterminate;
//   - otherwise the release public → published, and it is public with the
//     tag on head and the assets as built; still a draft →
//     publish_incomplete, the draft still there, no tag in the remote;
//   - where the publishing call took effect, the release is public after
//     the run, whatever the tool did next.
//
// Then the faults are cleared and the run repeated: already_published with
// no write call where the release was public, published otherwise —
// converged on head. In every row, once the release was public no later
// write call changed it (publicStaysPublic).
//
//mingos:tier 2
func TestPublishOutcomeFollowsTheReleaseReadBackAfterThePublishingCall(t *testing.T) {
	for _, row := range []struct {
		name   string
		mode   string // lose_publish_reply
		reads  string // reads_fail_after_publish
		effect bool   // the first publishing call takes effect
	}{
		{"took effect, 502", "502", "", true},
		{"took effect, connection reset", "reset", "", true},
		{"refused before effect", "refused", "", false},
		{"took effect, then reads 502", "502", "502", true},
		{"took effect, then reads reset", "502", "reset", true},
		{"refused, then reads 502", "refused", "502", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			s := w.gh()
			s.Faults.LosePublishReply, s.Faults.ReadsFailAfterPublish = row.mode, row.reads
			w.saveGH(s)

			r := w.run(w.env(), "publish", w.seed.head, "--yes")
			w.noUnsupported(w.calls())
			public := slices.ContainsFunc(w.gh().releasesFor("v0.1.0"), func(rel *ghRelease) bool { return !rel.Draft })
			if row.effect && !public {
				t.Errorf("the publishing call took effect, yet no release for v0.1.0 is public after the run")
			}
			switch {
			case row.reads != "":
				r.errorObject(t, "publish_indeterminate")
			case public:
				if o := str(t, r.ok(t), "outcome"); o != "published" {
					t.Errorf("outcome %q; the release reads back public: want published", o)
				}
			default:
				r.errorObject(t, "publish_incomplete")
			}
			if public {
				w.releaseIs("plain", "v0.1.0", w.seed.head)
			} else {
				if len(w.gh().releasesFor("v0.1.0")) == 0 {
					t.Errorf("no draft is left, yet the release never became public")
				}
				if c, ok := w.remoteRefs()["refs/tags/v0.1.0"]; ok {
					t.Errorf("the remote holds tag v0.1.0 (→ %s), yet no release is public", c)
				}
			}

			s = w.gh()
			s.Faults = ghFaults{}
			w.saveGH(s)
			start := len(w.calls())
			obj := w.run(w.env(), "publish", w.seed.head, "--yes").ok(t)
			want := "published"
			if public {
				want = "already_published"
				if ws := writes(w.calls()[start:]); len(ws) != 0 {
					t.Errorf("the rerun made write calls to a public release: %v", ws)
				}
			}
			if o := str(t, obj, "outcome"); o != want {
				t.Errorf("the rerun's outcome is %q; want %s", o, want)
			}
			w.converged("plain", "v0.1.0", w.seed.head)
			for _, p := range publicStaysPublic(w.calls(), row.effect) {
				t.Error(p)
			}
		})
	}
}

// changesPublic says whether a call would change a release that is public:
// delete it or an asset, upload (with --clobber an upload first deletes the
// asset of that name), create another, or make it a draft again.
func changesPublic(c ghCall) bool {
	switch c.Op {
	case "delete", "delete-asset", "api delete", "api delete-asset", "upload", "create", "api create":
		return true
	case "edit", "api update":
		return slices.ContainsFunc(c.Args, func(a string) bool {
			return a == "--draft" || a == "--draft=true" || a == "draft=true" || a == "-d"
		})
	}
	return false
}

// publicStaysPublic reads a world's gh calls: from the first call that
// made the release public on, no write call — in any run — changes it
// (harness header: once public, never taken back). That first call is the
// first publishing call that succeeded or, where the stand-in made the
// first one take effect and then fail, the first publishing call at all.
// It returns what does not hold.
func publicStaysPublic(cs []ghCall, effectThenFail bool) []string {
	first := slices.IndexFunc(cs, func(c ghCall) bool { return publishes(c) && (c.Exit == 0 || effectThenFail) })
	if first < 0 {
		return nil
	}
	var out []string
	for _, c := range cs[first+1:] {
		if c.Write && changesPublic(c) {
			out = append(out, fmt.Sprintf("after the release was public, gh was called to change it: %q", c.Args))
		}
	}
	return out
}

// Intent 怎么做「重跑收敛……已公开且全对报本已达成、已公开却对不上拒绝、不去改它」; 测什么「已公开且全对 → 本已达成；已公开却
// 对不上 → 拒绝」.
// Oracle: the fake GitHub already holds v0.1.0, public, tag on head, its
// assets the tool's own build of head — publish --yes reports
// already_published; with one program's bytes different, one missing,
// SHA256SUMS different, or an asset more (an Intel Mac build, 他要什么「不发 Intel
// Mac」), --dry-run and --yes are refused with published_mismatch and the
// same exit code. In every row gh
// receives no write call and the fake GitHub's releases and the remote's
// refs are as before.
//
//mingos:tier 2
func TestPublishOfAReleaseAlreadyPublic(t *testing.T) {
	for _, row := range []struct {
		name  string
		edit  func(map[string][]byte)
		code  string
		state string
	}{
		{"all as built", func(map[string][]byte) {}, "", "already_published"},
		{"one asset differs", func(f map[string][]byte) {
			b := slices.Clone(f["mingos_linux_arm64"])
			b[len(b)/2] ^= 0x01
			f["mingos_linux_arm64"] = b
		}, "published_mismatch", ""},
		{"one asset missing", func(f map[string][]byte) { delete(f, "mingos-install_windows_amd64.exe") }, "published_mismatch", ""},
		{"SHA256SUMS differs", func(f map[string][]byte) {
			f[sumsName] = append(slices.Clone(f[sumsName]), []byte(strings.Repeat("0", 64)+"  mingos_darwin_amd64\n")...)
		}, "published_mismatch", ""},
		{"an asset this release does not hold", func(f map[string][]byte) {
			f["mingos_darwin_amd64"] = []byte("an Intel Mac build\n")
		}, "published_mismatch", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			assets := w.releaseFiles(w.seed.head)
			row.edit(assets)
			w.presetRelease("v0.1.0", w.seed.head, false, assets)
			gh, refs := w.gh(), w.remoteRefs()

			if row.code != "" {
				dry := w.run(w.env(), "publish", w.seed.head, "--dry-run")
				dry.errorObject(t, row.code)
				yes := w.run(w.env(), "publish", w.seed.head, "--yes")
				yes.errorObject(t, row.code)
				sameRefusal(t, dry, yes)
			} else if o := str(t, w.run(w.env(), "publish", w.seed.head, "--yes").ok(t), "outcome"); o != row.state {
				t.Errorf("outcome %q; want %s", o, row.state)
			}
			w.noWrites()
			if after := w.gh(); mustJSON(after.Releases) != mustJSON(gh.Releases) {
				t.Errorf("the fake GitHub's releases changed")
			}
			sameMap(t, "the remote's refs", refs, w.remoteRefs())
		})
	}
}

// Intent 怎么做「标签已在且指向别的提交就拒」; 测什么「标签已在且指向别的提交 → 拒绝」.
// Oracle: the remote holds the tag v0.1.0 on base (no release): publish of
// head is refused with tag_taken by --dry-run and by --yes, gh receives no
// write call, the tag still names base. Control: the tag already on head —
// the publish goes through, converged on head, the tag still on head.
//
//mingos:tier 2
func TestPublishRefusesWhenTheTagNamesAnotherCommit(t *testing.T) {
	for _, row := range []struct {
		name string
		on   func(w *world) string
		code string
	}{
		{"on another commit", func(w *world) string { return w.seed.base }, "tag_taken"},
		{"on the commit itself", func(w *world) string { return w.seed.head }, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			on := row.on(w)
			w.tagRemote("v0.1.0", on)
			if row.code != "" {
				dry := w.run(w.env(), "publish", w.seed.head, "--dry-run")
				dry.errorObject(t, row.code)
				yes := w.run(w.env(), "publish", w.seed.head, "--yes")
				yes.errorObject(t, row.code)
				sameRefusal(t, dry, yes)
				w.noWrites()
			} else {
				w.run(w.env(), "publish", w.seed.head, "--yes").ok(t)
				w.noUnsupported(w.calls())
				w.converged("plain", "v0.1.0", w.seed.head)
			}
			if c := w.remoteRefs()["refs/tags/v0.1.0"]; c != on {
				t.Errorf("the tag v0.1.0 names %s; want it left on %s", c, on)
			}
		})
	}
}
