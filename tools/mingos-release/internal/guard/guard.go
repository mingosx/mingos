// Package guard is the release workflow's gate, run before anything else
// of a run: the run is the machine account's, on main; the commit is the
// run's own (the draft stage) and on the remote's main; and the merge
// queue has judged it — a run of .github/workflows/ci.yml on it whose
// latest attempt's job gate succeeded. It only reads, and reads what it
// judges from GitHub: a hosted runner's checkout holds one commit and no
// history.
package guard

import (
	"context"
	"slices"

	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
)

// The stages of the release workflow.
const (
	StageDraft   = "draft"
	StagePublish = "publish"
)

// Stages are the stages, in the order a release goes through them.
var Stages = []string{StageDraft, StagePublish}

// The names the gate reads on GitHub.
const (
	mainRef  = "refs/heads/main"
	mainName = "main"
	ciFile   = "ci.yml"
	gateJob  = "gate"
)

// Run is what the hosted runner says about the run (its variables).
type Run struct {
	Actor string // GITHUB_TRIGGERING_ACTOR: who triggered this attempt, a rerun's own; "" when not given
	Ref   string // GITHUB_REF
	SHA   string // GITHUB_SHA: the commit the run checks out
}

// Result is what guard reports.
type Result struct {
	Stage  string `json:"stage"`
	Commit string `json:"commit"`
	CIRun  int64  `json:"ci_run"` // the run of ci.yml whose gate passed the commit
}

// Actor refuses a run another account triggered, or reran: a rerun of
// failed jobs runs no gate again, so draft and publish-draft hold it too.
func Actor(actor string) error {
	if actor != github.MachineLogin {
		return failure.New(failure.WrongActor, map[string]string{"actor": actor},
			"the run was triggered by %q, not by the machine account %s", actor, github.MachineLogin)
	}
	return nil
}

// Check judges the run of stage on commit, in this order: who triggered
// it, its branch, for the draft stage that it is the run's own commit,
// that the commit is on main, that ci.yml's gate passed it.
func Check(ctx context.Context, gh github.GH, run Run, stage, commit string) (Result, error) {
	if err := Actor(run.Actor); err != nil {
		return Result{}, err
	}
	if run.Ref != mainRef {
		return Result{}, failure.New(failure.NotMainRef, map[string]string{"ref": run.Ref}, "the run is on %q, not on %s", run.Ref, mainRef)
	}
	if stage == StageDraft && commit != run.SHA {
		return Result{}, failure.New(failure.NotRunCommit, map[string]string{"commit": commit, "run_commit": run.SHA},
			"the draft stage names %s and the run checks out %s: a draft is made of the run's own commit, main's head", commit, run.SHA)
	}
	if _, err := OnMain(ctx, gh, commit); err != nil {
		return Result{}, err
	}
	id, err := ciGate(ctx, gh, commit)
	if err != nil {
		return Result{}, err
	}
	return Result{Stage: stage, Commit: commit, CIRun: id}, nil
}

// OnMain refuses a commit that is not main's head or an ancestor of it,
// and returns how main compares with it.
func OnMain(ctx context.Context, gh github.GH, commit string) (github.Comparison, error) {
	c, found, err := gh.Compare(ctx, commit, mainName)
	switch {
	case err != nil:
		return github.Comparison{}, err
	case !found || (c.Status != "identical" && c.Status != "ahead"):
		return github.Comparison{}, failure.New(failure.NotOnMain, map[string]string{"commit": commit, "compared": c.Status},
			"%s is not on main (main against it: %q)", commit, c.Status)
	}
	return c, nil
}

// ciGate is the run of ci.yml on commit whose latest attempt's job gate
// succeeded. A check of that name from another workflow or app, or a
// commit status, is not ci.yml's and does not count.
func ciGate(ctx context.Context, gh github.GH, commit string) (int64, error) {
	runs, err := gh.Runs(ctx, ciFile, commit)
	if err != nil {
		return 0, err
	}
	for _, r := range runs {
		if r.Path != ".github/workflows/"+ciFile || r.HeadSHA != commit {
			continue
		}
		jobs, err := gh.Jobs(ctx, r.ID)
		if err != nil {
			return 0, err
		}
		if slices.ContainsFunc(jobs, func(j github.Job) bool {
			return j.Name == gateJob && j.Status == "completed" && j.Conclusion == "success"
		}) {
			return r.ID, nil
		}
	}
	return 0, failure.New(failure.NoCIGate, map[string]string{"commit": commit},
		"no run of .github/workflows/%s on %s has a job %s that succeeded in its latest attempt", ciFile, commit, gateJob)
}
