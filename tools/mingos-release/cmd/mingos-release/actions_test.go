//go:build unix

package main

// The harness's side of what the fake GitHub (testdata/fakegh) adds for
// the hosted release path (intent 2026-12-18「发 v0.1.0：托管机器编草稿、三系统装
// 过，他在会话里说「发」才公开」): the run's temporary token, the repository's
// immutable-releases setting, tag names an immutable release has used, and
// the read-only side of Actions, checks and commit statuses that the guard
// and publish-draft read. Intent 替身「GitHub 发布接口用现有假 gh 补几种不规矩的形状（读回
// 丢失、422 标签被不可改发布用过、上传中途断、缺指纹、临时令牌调 `/user` 失败）」.
//
// Helpers (for the guard, draft and publish-draft tests):
//
//	func (w *world) runToken() string
//	    the world's stand-in for a workflow run's GITHUB_TOKEN (an
//	    installation token, "ghs_…"); made up, deterministic per world.
//	func (w *world) useRunToken() string
//	    registers runToken() in the fake as the run's temporary token —
//	    calls with it run as github-actions[bot] and GET /user answers 403
//	    "Resource not accessible by integration" — and returns it.
//	func (w *world) runnerEnv(sha string, extra ...string) []string
//	    the tool's environment as on a hosted runner of a run on main at
//	    sha: w.env() with GH_TOKEN the run token (useRunToken is called),
//	    GITHUB_TOKEN removed, GITHUB_ACTIONS=true, GITHUB_REPOSITORY,
//	    GITHUB_REF=refs/heads/main, GITHUB_SHA=sha, GITHUB_ACTOR and
//	    GITHUB_TRIGGERING_ACTOR the machine account; extra as for w.env.
//	    It also readies the working directory of the next run of the
//	    tool: a checkout of the run's commit (sha, or GITHUB_SHA in
//	    extra when it sets one) holding that one commit and no history,
//	    as actions/checkout leaves one by default (fetch-depth 1; review
//	    r3 中2) — r4RunnerCheckout.
//	func (w *world) mainHead() string
//	    the remote's main, full sha.
//	func (w *world) sideCommit(file string) string
//	    a new commit on the remote's branch "side", off main: in the
//	    repository, not on main.
//	func (w *world) ciRun(sha string, gates ...string) int64
//	    a run of .github/workflows/ci.yml on sha (event merge_group, title
//	    "ci"), one attempt per gate conclusion given ("success",
//	    "failure", …; none: one attempt, success), each attempt with a job
//	    "test (ubuntu-24.04)" (success) and a job "gate" of that conclusion,
//	    triggered by the machine account; returns the run's id.
//	func (w *world) otherWorkflowGate(sha, file, conclusion string) int64
//	    a run of .github/workflows/<file> on sha with a job named "gate".
//	func (w *world) foreignCheck(sha, name, conclusion, app string)
//	    a check run on sha made by another app (slug app), not by a run.
//	func (w *world) gateStatus(sha, state string)
//	    a commit status (statuses API) with context "gate".
//	func (w *world) releaseRun(r actReleaseRun) int64
//	    a run of .github/workflows/release.yml: event r.Event
//	    ("workflow_dispatch" when ""), title r.Title ("<stage> <sha>" when
//	    ""), on main at r.SHA, triggered by the machine account, status
//	    completed with r.Conclusion; with r.DraftID > 0 it carries the
//	    artifact "draft-id" holding one file "draft_id" = "<id>\n",
//	    expired when r.Expired. r.File other than "" puts it under
//	    another workflow file. r.Attempts, when given, are its attempts
//	    (who triggered each, how it ended; the last the current). Returns
//	    the run's id.
//	func (w *world) setImmutableReleases(on bool)
//	    the repository's "immutable releases" setting: a release made
//	    public while it is on comes back with immutable true; its assets
//	    and tag cannot be changed.
//	func (w *world) useImmutableTag(tag string)
//	    marks tag as used by an (since deleted) immutable release: creating
//	    or publishing a release under it is refused with 422.
//	func (w *world) callsWithOp(op string) []ghCall
//	    every gh call so far whose op is op ("api user", "api GET", …).
//	func (w *world) noRunTokenIn(r result)
//	    the run token — as it is or base64-encoded (r2HoldsSecret, the
//	    world token's test) — is not in what the tool printed, nor in any
//	    argument of gh or git so far, nor in git's environment (review r1
//	    低1).
//	func actGH(w *world, token string, args ...string) (stdout []byte, exit int)
//	    runs the world's gh (the fake, through its wrapper) by hand with
//	    GH_TOKEN=token; for the stand-in's own controls.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Workflow files the hosted path names (intent 怎么做「新加 `.github/workflows/release.yml`」;
// ci.yml is the gate's, whose job "gate" is the required check).
const (
	actCIFile      = "ci.yml"
	actReleaseFile = "release.yml"
	actDraftIDName = "draft-id" // the artifact the draft run hands its draft over in
	actDraftIDFile = "draft_id"
	actBot         = "github-actions[bot]"
)

func (w *world) runToken() string {
	return "ghs_run" + strings.TrimPrefix(w.token, "ghp_madeup")
}

func (w *world) useRunToken() string {
	w.t.Helper()
	s := w.gh()
	s.RunTokenSHA = sha([]byte(w.runToken()))
	w.saveGH(s)
	return w.runToken()
}

func (w *world) runnerEnv(sha string, extra ...string) []string {
	w.t.Helper()
	tok := w.useRunToken()
	base := []string{
		tokenVar + "=" + tok, "GITHUB_TOKEN",
		"GITHUB_ACTIONS=true", "GITHUB_REPOSITORY=" + repoName,
		"GITHUB_REF=refs/heads/main", "GITHUB_SHA=" + sha,
		"GITHUB_ACTOR=" + machineLogin, "GITHUB_TRIGGERING_ACTOR=" + machineLogin,
	}
	// The runner checks out the run's commit — GITHUB_SHA — not the commit
	// a command names: in the publish stage, with main moved on, the two
	// differ (review r4 中1). An extra GITHUB_SHA overrides sha here too.
	at := sha
	for _, kv := range extra {
		if v, ok := strings.CutPrefix(kv, "GITHUB_SHA="); ok {
			at = v
		}
	}
	w.cwd = w.r4RunnerCheckout(at)
	// The files a runner gives every step to write into; what lands there
	// is as public as the log (review r5 低3), so every run's privacy
	// checks read them too (noTokenIn, noRunTokenIn).
	w.stepFiles = nil
	for _, v := range []string{"GITHUB_STEP_SUMMARY", "GITHUB_OUTPUT"} {
		f, err := os.CreateTemp(w.root, strings.ToLower(v)+"-*")
		if err != nil {
			w.t.Fatal(err)
		}
		f.Close()
		w.stepFiles = append(w.stepFiles, f.Name())
		base = append(base, v+"="+f.Name())
	}
	return w.env(append(base, extra...)...)
}

func (w *world) mainHead() string {
	w.t.Helper()
	return w.remoteRefs()["refs/heads/main"]
}

func (w *world) sideCommit(file string) string {
	w.t.Helper()
	other := filepath.Join(w.root, "side-"+file)
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	if _, err := gitIn(w.root, env, "clone", "-q", w.remote, other); err != nil {
		w.t.Fatal(err)
	}
	c := w.commitIn(other, file, "on a side branch "+file)
	if _, err := gitIn(other, pinned(env, other), "push", "-q", "origin", "HEAD:refs/heads/side"); err != nil {
		w.t.Fatal(err)
	}
	return c
}

// actNewID hands out the fake's next id.
func actNewID(s *ghState) int64 {
	if s.NextID == 0 {
		s.NextID = 1000
	}
	s.NextID++
	return s.NextID
}

func (w *world) addRun(r *ghRun) int64 {
	w.t.Helper()
	s := w.gh()
	r.ID = 50000000000 + actNewID(&s)
	r.CheckSuiteID = 130000000000 + actNewID(&s)
	r.Created = time.Now().UTC().Format(time.RFC3339)
	for _, a := range r.Attempts {
		for _, j := range a.Jobs {
			j.ID = 150000000000 + actNewID(&s)
		}
	}
	for _, a := range r.Artifacts {
		a.ID = 4000000000 + actNewID(&s)
	}
	s.Runs = append(s.Runs, r)
	w.saveGH(s)
	return r.ID
}

func (w *world) ciRun(sha string, gates ...string) int64 {
	w.t.Helper()
	if len(gates) == 0 {
		gates = []string{"success"}
	}
	r := &ghRun{Path: ".github/workflows/" + actCIFile, Name: "ci", DisplayTitle: "ci", Event: "merge_group", HeadSHA: sha,
		HeadBranch: "gh-readonly-queue/main/pr-1-" + sha, Actor: machineLogin}
	for _, g := range gates {
		r.Attempts = append(r.Attempts, &ghAttempt{TriggeringActor: machineLogin, Status: "completed", Conclusion: g,
			Jobs: []*ghJob{{Name: "test (ubuntu-24.04)", Status: "completed", Conclusion: "success"}, {Name: "gate", Status: "completed", Conclusion: g}}})
	}
	return w.addRun(r)
}

func (w *world) otherWorkflowGate(sha, file, conclusion string) int64 {
	w.t.Helper()
	name := strings.TrimSuffix(file, ".yml")
	return w.addRun(&ghRun{Path: ".github/workflows/" + file, Name: name, DisplayTitle: name, Event: "push", HeadSHA: sha, HeadBranch: "main", Actor: machineLogin,
		Attempts: []*ghAttempt{{TriggeringActor: machineLogin, Status: "completed", Conclusion: conclusion,
			Jobs: []*ghJob{{Name: "gate", Status: "completed", Conclusion: conclusion}}}}})
}

func (w *world) foreignCheck(sha, name, conclusion, app string) {
	w.t.Helper()
	s := w.gh()
	s.CheckRuns = append(s.CheckRuns, &ghCheckRun{ID: 150000000000 + actNewID(&s), SHA: sha, Name: name, Status: "completed", Conclusion: conclusion,
		App: app, SuiteID: 130000000000 + actNewID(&s)})
	w.saveGH(s)
}

func (w *world) gateStatus(sha, state string) {
	w.t.Helper()
	s := w.gh()
	s.Statuses = append(s.Statuses, &ghCommitStatus{SHA: sha, Context: "gate", State: state})
	w.saveGH(s)
}

// actReleaseRun is a run of release.yml for releaseRun.
type actReleaseRun struct {
	Stage      string // "draft" or "publish"
	SHA        string
	Conclusion string // "success", "failure", …
	DraftID    int64  // > 0: the draft-id artifact holds it
	Expired    bool   // the artifact has expired
	Title      string // "": "<stage> <sha>"
	Event      string // "": workflow_dispatch
	File       string // "": release.yml
	// Attempts, when given, are the run's attempts in order (the last the
	// current, whose conclusion is the run's; Conclusion is then unused):
	// who triggered each and how it ended. A rerun of failed jobs on
	// GitHub runs only those and the jobs needing them; the jobs that had
	// succeeded (the guard among them) are carried into the new attempt
	// as they were (review r3 中1).
	Attempts []r4Attempt
}

// r4Attempt is one attempt of a release.yml run for releaseRun.
type r4Attempt struct {
	Actor      string // its triggering actor
	Conclusion string
}

func (w *world) releaseRun(r actReleaseRun) int64 {
	w.t.Helper()
	title := r.Title
	if title == "" {
		title = r.Stage + " " + r.SHA
	}
	event := r.Event
	if event == "" {
		event = "workflow_dispatch"
	}
	file := r.File
	if file == "" {
		file = actReleaseFile
	}
	attempts := r.Attempts
	if len(attempts) == 0 {
		attempts = []r4Attempt{{Actor: machineLogin, Conclusion: r.Conclusion}}
	}
	run := &ghRun{Path: ".github/workflows/" + file, Name: "release", DisplayTitle: title, Event: event, HeadSHA: r.SHA, HeadBranch: "main", Actor: attempts[0].Actor}
	for _, a := range attempts {
		run.Attempts = append(run.Attempts, &ghAttempt{TriggeringActor: a.Actor, Status: "completed", Conclusion: a.Conclusion,
			Jobs: []*ghJob{{Name: "guard", Status: "completed", Conclusion: "success"}, {Name: "smoke (macos-15)", Status: "completed", Conclusion: a.Conclusion},
				{Name: "summary", Status: "completed", Conclusion: a.Conclusion}}})
	}
	if r.DraftID > 0 {
		run.Artifacts = []*ghArtifact{{Name: actDraftIDName, Expired: r.Expired, Files: map[string]string{actDraftIDFile: fmt.Sprintf("%d\n", r.DraftID)}}}
	}
	return w.addRun(run)
}

func (w *world) setImmutableReleases(on bool) {
	w.t.Helper()
	s := w.gh()
	s.ImmutableReleases = on
	w.saveGH(s)
}

func (w *world) useImmutableTag(tag string) {
	w.t.Helper()
	s := w.gh()
	s.UsedImmutableTags = append(s.UsedImmutableTags, tag)
	w.saveGH(s)
}

func (w *world) callsWithOp(op string) []ghCall {
	w.t.Helper()
	var out []ghCall
	for _, c := range w.calls() {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

func (w *world) noRunTokenIn(r result) {
	w.t.Helper()
	tok := w.runToken()
	for _, where := range r3SecretSeen(w, r, tok) {
		w.t.Errorf("the run's token (as it is or base64-encoded) was %s", where)
	}
	for _, c := range w.calls() {
		for _, a := range c.Args {
			if r2HoldsSecret(a, tok) {
				w.t.Errorf("the run's token was an argument of gh: %q", c.Args)
			}
		}
	}
}

func actGH(w *world, token string, args ...string) ([]byte, int) {
	w.t.Helper()
	cmd := exec.Command(filepath.Join(w.bin, "gh"), args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", tokenVar + "=" + token}
	cmd.Dir = w.root
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return out.Bytes(), exit.ExitCode()
	case err != nil:
		w.t.Fatalf("gh %q: %v", args, err)
	}
	return out.Bytes(), 0
}
