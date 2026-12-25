//go:build linux || (unix && releasetests)

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// actFresh is base's world made new for one subtest: an empty fake
// GitHub and call log, the remote's main back on the seed's head and no
// side branch.
func actFresh(base *world, t *testing.T) *world {
	t.Helper()
	w := *base
	w.t, w.runs = t, nil
	if err := os.Remove(filepath.Join(w.ghDir, "calls.jsonl")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	w.initGitHub()
	env := append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote)
	if _, err := gitIn(w.root, env, "update-ref", "refs/heads/main", w.seed.head); err != nil {
		t.Fatal(err)
	}
	_, _ = gitIn(w.root, env, "update-ref", "-d", "refs/heads/side")
	return &w
}

// actGuardRow is one row of the guard's table.
type actGuardRow struct {
	name  string
	stage string
	// setup puts the world in the row's state and returns the commit to
	// name and the environment's extra entries (on top of runnerEnv(sha),
	// where sha is the commit unless the extra sets GITHUB_SHA).
	setup func(w *world) (commit string, extra []string)
	args  []string // nil: --stage stage --commit commit
	want  string   // the error code; "" for a pass; "usage" exits 2
	// noCalls: the refusal comes before any gh call. A usage row first
	// runs the same command line with its argument right, which passes.
	noCalls bool
}

// The guard (intent 怎么做「守门作业…这次运行的发起人（`github.triggering_actor`，重跑算按
// 重跑的人）是工作室机器号（登录名只住一处…）；ref 是主干；`commit` 在主干上；这个提交上有出自
// `.github/workflows/ci.yml`、名为 `gate`、结论为 success 的检查（按所属工作流文件认，同名的
// 别处检查、同名状态都不算）…`draft` 守门另要求 `commit` 就是这次运行的提交（主干头）」;
// 测什么「发起人（含重跑的人）不是机器号、ref 不是主干、`commit` 不在主干上、提交上没有出自
// `ci.yml` 的 `gate` success（只有同名状态、或出自别的工作流的同名检查，都算没有）→ 守门红…；
// `draft` 时 `commit` 不等于运行的提交 → 守门红」「两个 Go 子命令在临时令牌调 `/user` 失败时照常
// 工作」「两个 Go 子命令只认这次运行 GitHub 发的临时令牌，不再用 `gh api user` 核登录名」).
// The interface — guard --stage --commit, the runner's variables, the
// codes wrong_actor, not_main_ref, not_run_commit, not_on_main,
// no_ci_gate, no_token, the output's ci_run — is the tester's contract,
// asked of the implementation for testability; this test is its record.
//
// Oracle: each row breaks exactly one premise of a state that passes (the
// pass rows), so the code names the premise; the fake's runs, checks and
// statuses are shaped as GitHub's own answers for this repository were
// read (testdata/fakegh, Actions section). Every row: no write call, no
// call the stand-in does not know, no `gh api user`, the run's token in
// no output or argument.
//
//mingos:tier 2
func TestGuardLetsThroughOnlyTheMachineAccountsRunOnMainOfACommitWhoseCIGatePassed(t *testing.T) {
	t.Parallel()
	base := newWorld(t, "plain")
	head, parent := base.seed.head, base.seed.base
	onHead := func(w *world) (string, []string) { w.ciRun(head); return head, nil }
	rows := []actGuardRow{
		{name: "draft: the machine account's run on main at the commit, ci.yml's gate green: passes", stage: "draft", setup: onHead},
		{name: "publish: main has moved on since the commit, which is still on main: passes", stage: "publish", setup: func(w *world) (string, []string) {
			w.ciRun(head)
			moved := w.pushFromElsewhere("moved-1")
			return head, []string{"GITHUB_SHA=" + moved}
		}},
		{name: "ci.yml's gate red, then green when rerun: the latest attempt counts, passes", stage: "draft", setup: func(w *world) (string, []string) {
			w.ciRun(head, "failure", "success")
			return head, nil
		}},
		{name: "started by another account: wrong_actor", stage: "draft", want: "wrong_actor", setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{"GITHUB_ACTOR=" + personalLogin, "GITHUB_TRIGGERING_ACTOR=" + personalLogin}
		}},
		{name: "rerun by another account although the machine account started it: the one who reran counts, wrong_actor", stage: "publish", want: "wrong_actor", setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{"GITHUB_TRIGGERING_ACTOR=" + personalLogin}
		}},
		{name: "no triggering actor given, GITHUB_ACTOR the machine account: wrong_actor", stage: "draft", want: "wrong_actor", setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{"GITHUB_TRIGGERING_ACTOR"}
		}},
		{name: "run on another branch: not_main_ref", stage: "draft", want: "not_main_ref", setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{"GITHUB_REF=refs/heads/side"}
		}},
		{name: "run on a tag: not_main_ref", stage: "publish", want: "not_main_ref", setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{"GITHUB_REF=refs/tags/v0.1.0"}
		}},
		{name: "draft names a commit on main other than the run's: not_run_commit", stage: "draft", want: "not_run_commit", setup: func(w *world) (string, []string) {
			w.ciRun(parent)
			return parent, []string{"GITHUB_SHA=" + head}
		}},
		{name: "a commit off main, its own ci gate green: not_on_main", stage: "draft", want: "not_on_main", setup: func(w *world) (string, []string) {
			c := w.sideCommit("guard-side")
			w.ciRun(c)
			return c, nil
		}},
		{name: "a commit the repository does not hold: not_on_main", stage: "publish", want: "not_on_main", setup: func(w *world) (string, []string) {
			c := strings.Repeat("0123456789", 4)
			w.ciRun(c)
			return c, nil
		}},
		{name: "no ci run on the commit: no_ci_gate", stage: "draft", want: "no_ci_gate", setup: func(w *world) (string, []string) { return head, nil }},
		{name: "ci.yml's gate red: no_ci_gate", stage: "draft", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.ciRun(head, "failure")
			return head, nil
		}},
		{name: "ci.yml's gate green, then red when rerun: no_ci_gate", stage: "publish", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.ciRun(head, "success", "failure")
			return head, nil
		}},
		{name: "only a commit status named gate, success: no_ci_gate", stage: "draft", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.gateStatus(head, "success")
			return head, nil
		}},
		{name: "a green check named gate from another workflow file: no_ci_gate", stage: "draft", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.otherWorkflowGate(head, "other.yml", "success")
			return head, nil
		}},
		{name: "a green check named gate from another app: no_ci_gate", stage: "publish", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.foreignCheck(head, "gate", "success", "some-ci-app")
			return head, nil
		}},
		{name: "ci.yml's gate green on the parent only: no_ci_gate", stage: "draft", want: "no_ci_gate", setup: func(w *world) (string, []string) {
			w.ciRun(parent)
			return head, nil
		}},
		{name: "GH_TOKEN empty, the run's token in GITHUB_TOKEN: no_token before any gh call", stage: "draft", want: "no_token", noCalls: true, setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{tokenVar + "=", "GITHUB_TOKEN=" + w.runToken()}
		}},
		{name: "GH_TOKEN unset, gh's stored login there: no_token before any gh call", stage: "publish", want: "no_token", noCalls: true, setup: func(w *world) (string, []string) {
			c, _ := onHead(w)
			return c, []string{tokenVar}
		}},
		{name: "a stage that is neither draft nor publish: usage", want: "usage", noCalls: true, setup: onHead,
			args: []string{"guard", "--stage", "release", "--commit", head}},
		{name: "a short commit id: usage", want: "usage", noCalls: true, setup: onHead,
			args: []string{"guard", "--stage", "draft", "--commit", head[:12]}},
		{name: "a commit id in upper case: usage", want: "usage", noCalls: true, setup: onHead,
			args: []string{"guard", "--stage", "draft", "--commit", strings.ToUpper(head)}},
		{name: "no commit: usage", want: "usage", noCalls: true, setup: onHead,
			args: []string{"guard", "--stage", "draft"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := actFresh(base, t)
			commit, extra := r.setup(w)
			args := r.args
			if args == nil {
				args = []string{"guard", "--stage", r.stage, "--commit", commit}
			}
			if r.want == "usage" {
				// The same command line with the argument right passes: a
				// usage error here is the guard's own, not that of a tool
				// without a guard.
				good := w.run(w.runnerEnv(commit), "guard", "--stage", "draft", "--commit", commit)
				good.ok(t)
				if err := os.Remove(filepath.Join(w.ghDir, "calls.jsonl")); err != nil {
					t.Fatal(err)
				}
			}
			res := w.run(w.runnerEnv(commit, extra...), args...)
			cs := w.calls()
			if r.want == "" {
				obj := res.ok(t)
				if got := str(t, obj, "stage"); got != r.stage {
					t.Errorf("stage %q; want %q", got, r.stage)
				}
				if got := str(t, obj, "commit"); got != commit {
					t.Errorf("commit %q; want %q", got, commit)
				}
				var ciRuns []int64
				for _, run := range w.gh().Runs {
					if run.Path == ".github/workflows/"+actCIFile && run.HeadSHA == commit {
						ciRuns = append(ciRuns, run.ID)
					}
				}
				if got := field[int64](t, obj, "ci_run"); len(ciRuns) != 1 || got != ciRuns[0] {
					t.Errorf("ci_run %d; want the id of the ci.yml run on the commit, %v", got, ciRuns)
				}
				if len(cs) == 0 {
					t.Errorf("the guard passed without a single gh call: it read nothing of GitHub")
				}
			} else {
				res.errorObject(t, r.want)
			}
			if r.noCalls && len(cs) != 0 {
				t.Errorf("refused with %s after gh calls %v; want none", r.want, cs)
			}
			w.noWrites()
			if u := w.callsWithOp("api user"); len(u) != 0 {
				t.Errorf("the guard read the token's account (gh api user): %v; the run's token belongs to no user", u)
			}
			w.noRunTokenIn(res)
			if r.want == "" && r.stage == "draft" {
				// The stand-in's control for the two checks above: the run's
				// token asking for /user is refused as on GitHub and is seen.
				out, code := actGH(w, w.runToken(), "api", "user")
				if code == 0 || !strings.Contains(string(out), "Resource not accessible by integration") {
					t.Errorf("control: gh api user with the run's token exited %d with %s; want 403 Resource not accessible by integration", code, out)
				}
				if len(w.callsWithOp("api user")) != 1 {
					t.Errorf("control: the call log does not show the gh api user made by hand")
				}
			}
		})
	}
}
