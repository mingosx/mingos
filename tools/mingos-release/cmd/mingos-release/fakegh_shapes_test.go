//go:build linux || (unix && releasetests)

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The keys GitHub answered with, read on 2026-12-18 with read-only GETs on
// mingosx/mingos (actions/workflows/ci.yml/runs, actions/runs/{id}/jobs,
// commits/{sha}/check-runs, commits/{sha}/status, compare/{a}...{b},
// commits/{ref}, git/ref/heads/main); only the key names are kept — the
// answers named people's accounts, which stay out of this public
// repository. The artifact's keys are from GitHub's REST documentation
// (this repository had no artifact to read).
var (
	actRealRunKeys = []string{"actor", "artifacts_url", "cancel_url", "check_suite_id", "check_suite_node_id", "check_suite_url", "conclusion",
		"created_at", "display_title", "event", "head_branch", "head_commit", "head_repository", "head_sha", "html_url", "id", "jobs_url", "logs_url",
		"name", "node_id", "path", "previous_attempt_url", "pull_requests", "referenced_workflows", "repository", "rerun_url", "run_attempt",
		"run_number", "run_started_at", "status", "triggering_actor", "updated_at", "url", "workflow_id", "workflow_url"}
	actRealJobKeys = []string{"check_run_url", "completed_at", "conclusion", "created_at", "head_branch", "head_sha", "html_url", "id", "labels",
		"name", "node_id", "run_attempt", "run_id", "run_url", "runner_group_id", "runner_group_name", "runner_id", "runner_name", "started_at",
		"status", "steps", "url", "workflow_name"}
	actRealCheckRunKeys = []string{"app", "check_suite", "completed_at", "conclusion", "details_url", "external_id", "head_sha", "html_url", "id",
		"name", "node_id", "output", "pull_requests", "started_at", "status", "url"}
	actRealStatusKeys      = []string{"commit_url", "repository", "sha", "state", "statuses", "total_count", "url"}
	actRealCompareKeys     = []string{"ahead_by", "base_commit", "behind_by", "commits", "diff_url", "files", "html_url", "merge_base_commit", "patch_url", "permalink_url", "status", "total_commits", "url"}
	actRealCompareFileKeys = []string{"additions", "blob_url", "changes", "contents_url", "deletions", "filename", "patch", "raw_url", "sha", "status"}
	actRealCommitKeys      = []string{"author", "comments_url", "commit", "committer", "files", "html_url", "node_id", "parents", "sha", "stats", "url"}
	actRealRefKeys         = []string{"node_id", "object", "ref", "url"}
	actDocArtifactKeys     = []string{"archive_download_url", "created_at", "digest", "expired", "expires_at", "id", "name", "node_id", "size_in_bytes", "updated_at", "url", "workflow_run"}
)

// actKeysOf is the sorted keys of a JSON object.
func actKeysOf(t *testing.T, what string, raw json.RawMessage) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s is not a JSON object: %v\n%s", what, err, raw)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// actHasKeys: every key GitHub sent is in the stand-in's answer.
func actHasKeys(t *testing.T, what string, raw json.RawMessage, want []string) {
	t.Helper()
	got := actKeysOf(t, what, raw)
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("%s lacks %q, which GitHub sends; it has %v", what, k, got)
		}
	}
}

func actAPI(t *testing.T, w *world, token, endpoint string, extra ...string) ([]byte, int) {
	t.Helper()
	return actGH(w, token, append([]string{"api", endpoint}, extra...)...)
}

// The stand-in's own controls for what this intent adds to it (测试标准
// 「1.4」: the layer that reads raw answers is fed shapes recorded from the
// real service, and 「1.6」: a check is seen to accept the right thing before
// its refusals mean anything); intent 替身「GitHub 发布接口用现有假 gh 补几种不规矩的形状
// （读回丢失、422 标签被不可改发布用过、上传中途断、缺指纹、临时令牌调 `/user` 失败）」.
// Oracle: the key sets GitHub sent for this repository (above); the real
// git history of the world's bare remote for compare; GitHub's documented
// behaviour for the run's token (/user 403), immutable releases (no asset
// change, the tag never reused) and expired artifacts (410; gh run
// download skips them). Nothing of the tool runs here.
//
//mingos:tier 2
func TestFakeGitHubAnswersActionsChecksAndReleasesInGitHubsShapes(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	tok := w.useRunToken()
	head, parent := w.seed.head, w.seed.base
	ciID := w.ciRun(head, "failure", "success")
	draftRun := w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "success", DraftID: 1234})
	oldRun := w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, Conclusion: "success", DraftID: 999, Expired: true})
	w.otherWorkflowGate(head, "other.yml", "success")
	w.gateStatus(head, "success")
	side := w.sideCommit("shapes")
	R := "repos/" + repoName + "/"

	t.Run("runs: listed by workflow file and head_sha, newest first, in GitHub's shape", func(t *testing.T) {
		out, code := actAPI(t, w, tok, R+"actions/workflows/release.yml/runs?head_sha="+head+"&event=workflow_dispatch&status=success")
		var page struct {
			Total int               `json:"total_count"`
			Runs  []json.RawMessage `json:"workflow_runs"`
		}
		if code != 0 || json.Unmarshal(out, &page) != nil {
			t.Fatalf("exit %d: %s", code, out)
		}
		if page.Total != 2 || len(page.Runs) != 2 {
			t.Fatalf("total %d, %d runs; want the two release.yml runs", page.Total, len(page.Runs))
		}
		actHasKeys(t, "a run", page.Runs[0], actRealRunKeys)
		var first struct {
			ID           int64  `json:"id"`
			Path         string `json:"path"`
			DisplayTitle string `json:"display_title"`
			Attempt      int    `json:"run_attempt"`
			Trig         struct {
				Login string `json:"login"`
			} `json:"triggering_actor"`
		}
		_ = json.Unmarshal(page.Runs[0], &first)
		if first.ID != oldRun || first.Path != ".github/workflows/release.yml" || first.DisplayTitle != "draft "+head || first.Attempt != 1 || first.Trig.Login != machineLogin {
			t.Errorf("newest run %+v; want id %d, path .github/workflows/release.yml, title %q, attempt 1, triggered by the machine account", first, oldRun, "draft "+head)
		}
		out, _ = actAPI(t, w, tok, R+"actions/runs/"+actItoa(ciID))
		var run struct {
			Conclusion string `json:"conclusion"`
			Attempt    int    `json:"run_attempt"`
		}
		if json.Unmarshal(out, &run) != nil || run.Conclusion != "success" || run.Attempt != 2 {
			t.Errorf("the rerun ci run reads %s; want conclusion success of attempt 2", out)
		}
	})

	t.Run("jobs: the latest attempt's, unless filter=all; a job's id is its check run's", func(t *testing.T) {
		out, _ := actAPI(t, w, tok, R+"actions/runs/"+actItoa(ciID)+"/jobs")
		var jobs struct {
			Jobs []json.RawMessage `json:"jobs"`
		}
		if json.Unmarshal(out, &jobs) != nil || len(jobs.Jobs) != 2 {
			t.Fatalf("jobs of the latest attempt: %s", out)
		}
		actHasKeys(t, "a job", jobs.Jobs[0], actRealJobKeys)
		out, _ = actAPI(t, w, tok, R+"actions/runs/"+actItoa(ciID)+"/jobs?filter=all")
		if json.Unmarshal(out, &jobs) != nil || len(jobs.Jobs) != 4 {
			t.Errorf("jobs of every attempt: %s; want 4", out)
		}
	})

	t.Run("check runs: one per job, newest of each name; another workflow's gate is in another suite", func(t *testing.T) {
		out, _ := actAPI(t, w, tok, R+"commits/"+head+"/check-runs?check_name=gate")
		var crs struct {
			Runs []json.RawMessage `json:"check_runs"`
		}
		if json.Unmarshal(out, &crs) != nil || len(crs.Runs) != 2 {
			t.Fatalf("gate check runs on head: %s; want two (ci.yml's latest, other.yml's)", out)
		}
		actHasKeys(t, "a check run", crs.Runs[0], actRealCheckRunKeys)
		suites := map[int64]string{}
		for _, raw := range crs.Runs {
			var c struct {
				Conclusion string `json:"conclusion"`
				Suite      struct {
					ID int64 `json:"id"`
				} `json:"check_suite"`
				App struct {
					Slug string `json:"slug"`
				} `json:"app"`
			}
			_ = json.Unmarshal(raw, &c)
			suites[c.Suite.ID] = c.Conclusion
			if c.App.Slug != "github-actions" {
				t.Errorf("a run's check names app %q; want github-actions", c.App.Slug)
			}
		}
		var ci ghRun
		for _, r := range w.gh().Runs {
			if r.ID == ciID {
				ci = *r
			}
		}
		if suites[ci.CheckSuiteID] != "success" || len(suites) != 2 {
			t.Errorf("suites %v; want ci.yml's run's suite %d with its latest gate, success, and another suite", suites, ci.CheckSuiteID)
		}
	})

	t.Run("statuses: the combined status is not a check", func(t *testing.T) {
		out, _ := actAPI(t, w, tok, R+"commits/"+head+"/status")
		actHasKeys(t, "the combined status", out, actRealStatusKeys)
		var s struct {
			State string `json:"state"`
		}
		if json.Unmarshal(out, &s) != nil || s.State != "success" {
			t.Errorf("combined status %s; want success from the one status", out)
		}
	})

	t.Run("compare: head against base, from the remote's real history", func(t *testing.T) {
		for _, c := range []struct{ base, head, status string }{
			{"main", parent, "behind"}, {parent, "main", "ahead"}, {"main", head, "identical"}, {"main", side, "ahead"}, {side, parent, "behind"},
		} {
			out, code := actAPI(t, w, tok, R+"compare/"+c.base+"..."+c.head)
			actHasKeys(t, "compare", out, actRealCompareKeys)
			var cmp struct {
				Status string            `json:"status"`
				Files  []json.RawMessage `json:"files"`
			}
			if code != 0 || json.Unmarshal(out, &cmp) != nil || cmp.Status != c.status {
				t.Errorf("compare %s...%s: %s; want status %s", c.base, c.head, out, c.status)
			}
			if len(cmp.Files) > 0 {
				actHasKeys(t, "a compared file", cmp.Files[0], actRealCompareFileKeys)
			}
		}
		out, code := actAPI(t, w, tok, R+"compare/main..."+strings.Repeat("ab", 20))
		if code == 0 || !strings.Contains(string(out), `"Not Found"`) {
			t.Errorf("compare with an unknown commit: exit %d, %s; want 404 Not Found", code, out)
		}
		out, _ = actAPI(t, w, tok, R+"commits/main")
		actHasKeys(t, "a commit", out, actRealCommitKeys)
		out, _ = actAPI(t, w, tok, R+"git/ref/heads/main")
		actHasKeys(t, "a ref", out, actRealRefKeys)
		if !strings.Contains(string(out), head) {
			t.Errorf("main's ref %s does not name head %s", out, head)
		}
	})

	t.Run("artifacts: listed with expired, zip download, 410 once expired, gh run download skips expired", func(t *testing.T) {
		out, _ := actAPI(t, w, tok, R+"actions/runs/"+actItoa(draftRun)+"/artifacts")
		var arts struct {
			Artifacts []json.RawMessage `json:"artifacts"`
		}
		if json.Unmarshal(out, &arts) != nil || len(arts.Artifacts) != 1 {
			t.Fatalf("artifacts: %s", out)
		}
		actHasKeys(t, "an artifact", arts.Artifacts[0], actDocArtifactKeys)
		var a struct {
			ID int64 `json:"id"`
		}
		_ = json.Unmarshal(arts.Artifacts[0], &a)
		zipped, code := actAPI(t, w, tok, R+"actions/artifacts/"+actItoa(a.ID)+"/zip")
		zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
		if code != 0 || err != nil || len(zr.File) != 1 || zr.File[0].Name != actDraftIDFile {
			t.Fatalf("zip download: exit %d, %v", code, err)
		}
		f, _ := zr.File[0].Open()
		var b bytes.Buffer
		_, _ = b.ReadFrom(f)
		if b.String() != "1234\n" {
			t.Errorf("draft_id holds %q; want \"1234\\n\"", b.String())
		}
		out, _ = actAPI(t, w, tok, R+"actions/runs/"+actItoa(oldRun)+"/artifacts")
		_ = json.Unmarshal(out, &arts)
		_ = json.Unmarshal(arts.Artifacts[0], &a)
		if out, code := actAPI(t, w, tok, R+"actions/artifacts/"+actItoa(a.ID)+"/zip"); code == 0 || !strings.Contains(string(out), "expired") {
			t.Errorf("expired artifact's zip: exit %d, %s; want 410 Artifact has expired", code, out)
		}
		dir := filepath.Join(w.root, "dl")
		if _, code := actGH(w, tok, "run", "download", actItoa(draftRun), "-n", actDraftIDName, "-D", dir, "-R", repoName); code != 0 {
			t.Fatalf("gh run download of the draft run exited %d", code)
		}
		if data, err := os.ReadFile(filepath.Join(dir, actDraftIDFile)); err != nil || string(data) != "1234\n" {
			t.Errorf("gh run download put %q, %v at %s; want 1234", data, err, filepath.Join(dir, actDraftIDFile))
		}
		if _, code := actGH(w, tok, "run", "download", actItoa(oldRun), "-n", actDraftIDName, "-D", filepath.Join(w.root, "dl2"), "-R", repoName); code == 0 {
			t.Errorf("gh run download of an expired artifact succeeded; want \"no valid artifacts found to download\"")
		}
	})

	t.Run("the run's token: /user 403, releases it makes are github-actions[bot]'s", func(t *testing.T) {
		out, code := actAPI(t, w, tok, "user")
		if code == 0 || !strings.Contains(string(out), "Resource not accessible by integration") {
			t.Errorf("/user with the run's token: exit %d, %s; want 403", code, out)
		}
		out, code = actAPI(t, w, tok, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.1", "-F", "draft=true", "-f", "target_commitish="+head)
		var rel struct {
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
			Immutable *bool `json:"immutable"`
		}
		if code != 0 || json.Unmarshal(out, &rel) != nil || rel.Author.Login != actBot || rel.Immutable == nil {
			t.Errorf("a draft made with the run's token: exit %d, %s; want author %s and an immutable field", code, out, actBot)
		}
		if out, code := actAPI(t, w, w.token, "user"); code != 0 || !strings.Contains(string(out), machineLogin) {
			t.Errorf("control: /user with the machine account's token: exit %d, %s", code, out)
		}
	})

	t.Run("immutable releases: public is immutable, assets and tag fixed, the tag never reused; off: mutable", func(t *testing.T) {
		w.setImmutableReleases(true)
		w.presetRelease("v0.0.2", head, true, map[string][]byte{"a.txt": []byte("a")})
		var id int64
		for _, r := range w.gh().Releases {
			if r.Tag == "v0.0.2" {
				id = r.ID
			}
		}
		out, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.0.2", "-f", "make_latest=true")
		if code != 0 || !strings.Contains(string(out), `"immutable":true`) {
			t.Fatalf("publishing with immutable releases on: exit %d, %s; want immutable true", code, out)
		}
		p := filepath.Join(w.root, "b.txt")
		w.write(p, "b")
		if _, code := actGH(w, tok, "release", "upload", "v0.0.2", p, "-R", repoName); code == 0 {
			t.Errorf("an upload to an immutable release went through")
		}
		if _, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "DELETE"); code != 0 {
			t.Fatalf("deleting the immutable release failed")
		}
		out, code = actAPI(t, w, tok, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.2", "-F", "draft=true")
		if code == 0 || !strings.Contains(string(out), "immutable") {
			t.Errorf("a new draft under the tag of a deleted immutable release: exit %d, %s; want 422", code, out)
		}
		w.useImmutableTag("v0.0.3")
		if _, code := actAPI(t, w, tok, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.3", "-F", "draft=true"); code == 0 {
			t.Errorf("a draft under a tag marked used went through")
		}
		w.setImmutableReleases(false)
		w.presetRelease("v0.0.4", head, true, nil)
		for _, r := range w.gh().Releases {
			if r.Tag == "v0.0.4" {
				id = r.ID
			}
		}
		if out, _ := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.0.4"); !strings.Contains(string(out), `"immutable":false`) {
			t.Errorf("publishing with the setting off: %s; want immutable false", out)
		}
	})

	// Review r1 中5: where the stand-in was tidier than GitHub. Each shape's
	// source is in fakegh's own comments (REST documentation of releases
	// and of compare, read 2026-12-18; gh api --help).
	t.Run("make_latest is a string enum; --input sends the body; the run's token cannot touch a release whose target changes workflows; compare names renames, stops at 300 files, lists them on page 1 only", func(t *testing.T) {
		out, code := actAPI(t, w, tok, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.6", "-F", "draft=true", "-f", "target_commitish="+head)
		var made struct {
			ID int64 `json:"id"`
		}
		if code != 0 || json.Unmarshal(out, &made) != nil {
			t.Fatalf("a draft with the run's token: exit %d, %s", code, out)
		}
		rel := R + "releases/" + actItoa(made.ID)
		for _, bad := range []string{"-F", "-f"} {
			v := "make_latest=true"
			if bad == "-f" {
				v = "make_latest=maybe"
			}
			if out, code := actAPI(t, w, tok, rel, "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.0.6", bad, v); code == 0 || !strings.Contains(string(out), "make_latest") {
				t.Errorf("PATCH with %s %s: exit %d, %s; want a 422 naming make_latest", bad, v, code, out)
			}
		}
		for _, r := range w.gh().releasesFor("v0.0.6") {
			if !r.Draft {
				t.Errorf("a refused make_latest still made v0.0.6 public")
			}
		}

		body := filepath.Join(w.root, "r2-body.json")
		w.write(body, `{"draft": false, "tag_name": "v0.0.6", "make_latest": "true"}`)
		n := len(w.calls())
		if out, code := actAPI(t, w, tok, rel, "-X", "PATCH", "--input", body); code != 0 || !strings.Contains(string(out), `"draft":false`) {
			t.Errorf("PATCH --input: exit %d, %s; want the release public", code, out)
		}
		if c := w.calls()[n]; c.Params["draft"] != false || c.Params["make_latest"] != "true" || !pdPublishes(c) || !pdMarksLatest(c) {
			t.Errorf("the --input call logged params %v; want draft false, make_latest \"true\", seen as publishing and marking the latest", c.Params)
		}
		w.write(body, `{"tag_name": "v0.0.7", "draft": true, "target_commitish": "`+head+`", "make_latest": true}`)
		if out, code := actAPI(t, w, tok, R+"releases", "-X", "POST", "--input", body); code == 0 || !strings.Contains(string(out), "make_latest") {
			t.Errorf("POST --input with make_latest a JSON boolean: exit %d, %s; want a 422", code, out)
		}

		wf := r2SideCommit(t, w, "r2-wf", func(dir string) {
			w.write(filepath.Join(dir, ".github", "workflows", "extra.yml"), "on: push\n")
		})
		out, code = actAPI(t, w, tok, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.8", "-F", "draft=true", "-f", "target_commitish="+wf)
		if code == 0 || !strings.Contains(string(out), `"Not Found"`) {
			t.Errorf("a draft with the run's token on a commit adding a workflow file: exit %d, %s; want 404 Not Found", code, out)
		}
		if out, code := actAPI(t, w, w.token, R+"releases", "-X", "POST", "-f", "tag_name=v0.0.8", "-F", "draft=true", "-f", "target_commitish="+wf); code != 0 {
			t.Errorf("control: the machine account's token on the same commit: exit %d, %s", code, out)
		}
		var onWF int64
		for _, r := range w.gh().releasesFor("v0.0.8") {
			onWF = r.ID
		}
		if out, code := actAPI(t, w, tok, R+"releases/"+actItoa(onWF), "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.0.8", "-f", "make_latest=true"); code == 0 || !strings.Contains(string(out), `"Not Found"`) {
			t.Errorf("publishing with the run's token a draft whose target adds a workflow file: exit %d, %s; want 404", code, out)
		}
		for _, r := range w.gh().releasesFor("v0.0.8") {
			if !r.Draft {
				t.Errorf("the refused publish made v0.0.8 public")
			}
		}

		ren := r2SideCommit(t, w, "r2-ren", func(dir string) {
			if _, err := gitIn(dir, pinned(goEnv(filepath.Join(w.root, "gitonly-home")), dir), "mv", "go.mod", "go.mod.moved"); err != nil {
				t.Fatal(err)
			}
		})
		out, _ = actAPI(t, w, tok, R+"compare/main..."+ren)
		var cmp struct {
			Files []struct {
				Filename string `json:"filename"`
				Status   string `json:"status"`
				Previous string `json:"previous_filename"`
			} `json:"files"`
		}
		if json.Unmarshal(out, &cmp) != nil || len(cmp.Files) != 1 || cmp.Files[0].Status != "renamed" || cmp.Files[0].Previous != "go.mod" || cmp.Files[0].Filename != "go.mod.moved" {
			t.Errorf("compare across a rename: %s; want one file, renamed, previous_filename go.mod", out)
		}
		many := r2SideCommit(t, w, "r2-many", func(dir string) {
			for i := range 301 {
				w.write(filepath.Join(dir, "many", fmt.Sprintf("f%03d.txt", i)), fmt.Sprintf("file %d\n", i))
			}
		})
		for _, c := range []struct {
			q    string
			want int
		}{{"", 300}, {"?page=2", 0}} {
			out, _ := actAPI(t, w, tok, R+"compare/main..."+many+c.q)
			if json.Unmarshal(out, &cmp) != nil || len(cmp.Files) != c.want {
				t.Errorf("compare with 301 changed files%s lists %d files; want %d", c.q, len(cmp.Files), c.want)
			}
		}
	})

	t.Run("anything not copied is refused loudly and logged as unsupported", func(t *testing.T) {
		before := len(w.callsWithOp("unsupported"))
		for _, args := range [][]string{
			{"api", R + "actions/runs/" + actItoa(ciID) + "/logs"},
			{"api", R + "actions/workflows/ci.yml/runs?created=>2026-01-01"},
			{"run", "list", "-R", repoName},
			{"api", R + "compare/main.." + parent},
		} {
			if _, code := actGH(w, tok, args...); code == 0 {
				t.Errorf("gh %q succeeded; the stand-in must refuse what it does not copy", args)
			}
		}
		if got := len(w.callsWithOp("unsupported")) - before; got != 4 {
			t.Errorf("%d of 4 calls logged as unsupported", got)
		}
	})

	// Review r3 中1: a run's attempts one by one, as read on 2026-12-18
	// from a run of this repository with two attempts — GET actions/runs/
	// {id}/attempts/{n} has the run's keys, run_attempt n, that attempt's
	// triggering_actor and conclusion, previous_attempt_url the attempt
	// before (null for the first); …/attempts/{n}/jobs that attempt's
	// jobs; an attempt past the last is 404.
	// Developer's stop on the stand-in (2026-12-18): the bytes of a draft's
	// asset are reachable as on GitHub — GET …/releases/assets/{id} with
	// Accept: application/octet-stream gives them as stored; without it,
	// the asset's JSON.
	t.Run("an asset's bytes: Accept application/octet-stream gives them, of a draft too; without it the JSON", func(t *testing.T) {
		body := []byte("abc\x00def\n")
		w.presetRelease("v0.0.9", head, true, map[string][]byte{"SHA256SUMS": body})
		var aid int64
		for _, r := range w.gh().Releases {
			if r.Tag == "v0.0.9" {
				aid = r.Assets[0].ID
			}
		}
		raw, code := actAPI(t, w, tok, R+"releases/assets/"+actItoa(aid), "-H", "Accept: application/octet-stream")
		if code != 0 || !bytes.Equal(raw, body) {
			t.Errorf("asset %d with Accept octet-stream: exit %d, %q; want exit 0 and %q", aid, code, raw, body)
		}
		js, code := actAPI(t, w, tok, R+"releases/assets/"+actItoa(aid))
		if code != 0 || !strings.Contains(string(js), `"name":"SHA256SUMS"`) {
			t.Errorf("asset %d without the header: exit %d, %s; want its JSON", aid, code, js)
		}
	})

	// Review r19 低2: an immutable release may still be marked prerelease
	// ("Only the assets and tag are locked"), and a prerelease is never the
	// latest.
	t.Run("an immutable release can be marked prerelease, and is then not the latest", func(t *testing.T) {
		w.setImmutableReleases(true)
		w.presetRelease("v0.0.7", head, true, map[string][]byte{"a.txt": []byte("a")})
		var id int64
		for _, r := range w.gh().Releases {
			if r.Tag == "v0.0.7" {
				id = r.ID
			}
		}
		if out, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-F", "draft=false", "-f", "tag_name=v0.0.7", "-f", "make_latest=true"); code != 0 {
			t.Fatalf("publishing: exit %d, %s", code, out)
		}
		out, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-F", "prerelease=true")
		if code != 0 || !strings.Contains(string(out), `"prerelease":true`) {
			t.Errorf("marking the immutable release prerelease: exit %d, %s; want it done", code, out)
		}
		// Read the way the tool reads it (review r20 低): GET releases/latest.
		if out, code := actAPI(t, w, tok, R+"releases/latest"); code == 0 && strings.Contains(string(out), `"id":`+actItoa(id)+`,`) {
			t.Errorf("releases/latest still answers the prerelease %d: %s", id, out)
		}
		// Title and notes stay editable; the tag does not.
		if out, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-f", "name=renamed", "-f", "body=new notes"); code != 0 || !strings.Contains(string(out), `"name":"renamed"`) {
			t.Errorf("renaming the immutable release: exit %d, %s; want it done", code, out)
		}
		if _, code := actAPI(t, w, tok, R+"releases/"+actItoa(id), "-X", "PATCH", "-f", "tag_name=v0.0.70"); code == 0 {
			t.Errorf("retagging the immutable release went through; want 422")
		}
		// The same by gh release edit --prerelease (gh release edit has no -p).
		w.presetRelease("v0.0.71", head, false, map[string][]byte{"b.txt": []byte("b")})
		if out, code := actGH(w, tok, "release", "edit", "v0.0.71", "-R", repoName, "--prerelease"); code != 0 {
			t.Errorf("gh release edit --prerelease: exit %d, %s", code, out)
		}
		for _, r := range w.gh().Releases {
			if r.Tag == "v0.0.71" && (!r.Prerelease || r.Latest) {
				t.Errorf("after gh release edit --prerelease, v0.0.71 prerelease %v latest %v; want true, false", r.Prerelease, r.Latest)
			}
		}
	})

	t.Run("attempts: each its own triggering actor and conclusion", func(t *testing.T) {
		rerun := w.releaseRun(actReleaseRun{Stage: "draft", SHA: head, DraftID: 77,
			Attempts: []r4Attempt{{Actor: machineLogin, Conclusion: "failure"}, {Actor: personalLogin, Conclusion: "success"}}})
		type attempt struct {
			Attempt    int     `json:"run_attempt"`
			Conclusion string  `json:"conclusion"`
			Previous   *string `json:"previous_attempt_url"`
			Trig       struct {
				Login string `json:"login"`
			} `json:"triggering_actor"`
		}
		for n, want := range []struct {
			actor, conclusion string
		}{{machineLogin, "failure"}, {personalLogin, "success"}} {
			out, code := actAPI(t, w, tok, R+"actions/runs/"+actItoa(rerun)+"/attempts/"+strconv.Itoa(n+1))
			var a attempt
			if code != 0 || json.Unmarshal(out, &a) != nil {
				t.Fatalf("attempt %d: exit %d: %s", n+1, code, out)
			}
			actHasKeys(t, "an attempt", out, actRealRunKeys)
			if a.Attempt != n+1 || a.Conclusion != want.conclusion || a.Trig.Login != want.actor || (a.Previous == nil) != (n == 0) {
				t.Errorf("attempt %d reads %+v; want run_attempt %d, conclusion %s, triggered by %s, previous_attempt_url set past the first", n+1, a, n+1, want.conclusion, want.actor)
			}
			out, _ = actAPI(t, w, tok, R+"actions/runs/"+actItoa(rerun)+"/attempts/"+strconv.Itoa(n+1)+"/jobs")
			var jobs struct {
				Jobs []struct {
					Attempt int `json:"run_attempt"`
				} `json:"jobs"`
			}
			if json.Unmarshal(out, &jobs) != nil || len(jobs.Jobs) == 0 || jobs.Jobs[0].Attempt != n+1 {
				t.Errorf("jobs of attempt %d: %s", n+1, out)
			}
		}
		var run attempt
		out, _ := actAPI(t, w, tok, R+"actions/runs/"+actItoa(rerun))
		if json.Unmarshal(out, &run) != nil || run.Attempt != 2 || run.Trig.Login != personalLogin || run.Conclusion != "success" {
			t.Errorf("the run reads %s; want its last attempt: 2, the rerunner, success", out)
		}
		if _, code := actAPI(t, w, tok, R+"actions/runs/"+actItoa(rerun)+"/attempts/3"); code == 0 {
			t.Errorf("an attempt past the last answered; GitHub says 404")
		}
	})
}

func actItoa(n int64) string { return strconv.FormatInt(n, 10) }

// r2SideCommit clones the remote, lets edit change the clone, commits
// everything and pushes it to refs/heads/<branch>; it returns the commit.
func r2SideCommit(t *testing.T, w *world, branch string, edit func(dir string)) string {
	t.Helper()
	dir := r10FreshDir(w, "side-"+branch)
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	if _, err := gitIn(w.root, env, "clone", "-q", w.remote, dir); err != nil {
		t.Fatal(err)
	}
	edit(dir)
	pin := pinned(env, dir)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "side " + branch}, {"push", "-q", "origin", "HEAD:refs/heads/" + branch}} {
		if _, err := gitIn(dir, pin, args...); err != nil {
			t.Fatal(err)
		}
	}
	c, err := gitIn(dir, pin, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(c)
}
