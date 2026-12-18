// Package publishdraft makes public the draft he was shown, with one call,
// and judges the outcome by reading the release back — never by the
// call's reply, which can be lost after the call took effect.
//
// Every premise is read before the call, in this order, and a run that
// fails one writes nothing:
//
//  1. the draft is public already, immutable, its tag on the commit and
//     its files the SHA256SUMS he saw: already_published, only read;
//  2. the tag names another commit on the remote, or a release of it is
//     public any other way: tag_taken;
//  3. a run of release.yml dispatched on main, titled "draft <commit>",
//     ended green, every attempt triggered by the machine account, and
//     handed over a draft id in its draft-id artifact: else no_green_draft;
//  4. the id given is one so handed over, and its draft is the one draft
//     of its tag, on the commit, holding exactly the release's files with
//     the server fingerprints its SHA256SUMS names: else draft_mismatch;
//  5. that SHA256SUMS is the one he saw (its sha256 given): else
//     sums_mismatch;
//  6. nothing under .github/workflows/ changed between the commit and
//     main's head, as GitHub's comparison shows it: else
//     workflows_changed — GitHub refuses the run's token any change of a
//     release on such a commit.
//
// A dry run stops there. Once the call is made nothing more is written: a
// public release is never changed.
package publishdraft

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
	"github.com/mingosx/mingos/tools/mingos-release/internal/guard"
	"github.com/mingosx/mingos/tools/mingos-release/internal/release"
)

// What the green draft run is known by.
const (
	workflowFile = "release.yml"
	artifactName = "draft-id"
	artifactFile = "draft_id"
	workflowsDir = ".github/workflows/"
)

// Outcome is how a publish-draft ended.
type Outcome string

const (
	Published        Outcome = "published"
	AlreadyPublished Outcome = "already_published"
)

// Request is what publish-draft is asked.
type Request struct {
	Commit  string // 40 hex digits
	DraftID int64
	Sums    string // the sha256 of the SHA256SUMS he saw
	DryRun  bool
}

// Result is what publish-draft reports.
type Result struct {
	DryRun    bool           `json:"dry_run"`
	Outcome   Outcome        `json:"outcome"` // a dry run's: what the run would report
	ReleaseID int64          `json:"release_id"`
	Tag       string         `json:"tag"`
	Commit    string         `json:"commit"`
	Immutable bool           `json:"immutable"` // as read: a dry run's is the draft's
	URL       string         `json:"url"`
	Files     []release.File `json:"files"` // as the server reports them
}

// Publish publishes the draft req names, or with req.DryRun checks
// everything a run checks. tmp is a directory of the run's own, for the
// artifacts it downloads.
func Publish(ctx context.Context, gh github.GH, req Request, tmp string) (Result, error) {
	rels, err := gh.Releases(ctx)
	if err != nil {
		return Result{}, err
	}
	i := slices.IndexFunc(rels, func(r github.Release) bool { return r.ID == req.DraftID })
	if i >= 0 {
		done, err := taken(ctx, gh, req, rels, rels[i])
		if err != nil {
			return Result{}, err
		}
		if done != nil {
			return *done, nil
		}
	}
	ids, err := greenDraftIDs(ctx, gh, req.Commit, tmp)
	if err != nil {
		return Result{}, err
	}
	if len(ids) == 0 {
		return Result{}, failure.New(failure.NoGreenDraft, map[string]string{"commit": req.Commit},
			"no green run of .github/workflows/%s titled \"draft %s\", triggered only by the machine account, handed over a draft id", workflowFile, req.Commit)
	}
	if i < 0 || !slices.Contains(ids, req.DraftID) {
		return Result{}, mismatch(req, []string{fmt.Sprintf("draft %d is not a draft a green draft run handed over (they handed over %v), or it is gone", req.DraftID, ids)})
	}
	d := rels[i]
	sums, err := draftSums(ctx, gh, req, rels, d)
	if err != nil {
		return Result{}, err
	}
	if sums.Self != req.Sums {
		return Result{}, failure.New(failure.SumsMismatch, map[string]string{"want": req.Sums, "got": sums.Self},
			"the draft's %s has the sha256 %s, not %s", contract.SumsName, sums.Self, req.Sums)
	}
	if err := workflowsSame(ctx, gh, req.Commit); err != nil {
		return Result{}, err
	}
	res := Result{DryRun: req.DryRun, Outcome: Published, ReleaseID: d.ID, Tag: d.Tag, Commit: req.Commit, Immutable: d.Immutable, URL: d.URL, Files: release.Listed(d.Assets)}
	if req.DryRun {
		return res, nil
	}
	return publish(ctx, gh, req, d, sums)
}

// taken judges the release req names against its tag: a public release
// of the tag as he saw it published is done (already_published, the
// result); the tag on the remote naming another commit (or no commit), or
// a public release of the tag any other way, is tag_taken. The tag
// already on the commit beside the draft is not taken: publishing uses it
// as it is. Neither: nil, nil.
func taken(ctx context.Context, gh github.GH, req Request, rels []github.Release, r github.Release) (*Result, error) {
	on, found, err := gh.TagCommit(ctx, r.Tag)
	if err != nil {
		return nil, err
	}
	pub := slices.IndexFunc(rels, func(o github.Release) bool { return o.Tag == r.Tag && !o.Draft })
	var diff []string
	switch {
	case pub >= 0:
		p := rels[pub]
		sums, err := sumsOf(ctx, gh, p)
		if err != nil {
			return nil, err
		}
		diff = publicDifferences(p, sums, req.Commit, on, found)
		if p.ID != r.ID {
			diff = append(diff, fmt.Sprintf("the public release of %s is %d, not %d", r.Tag, p.ID, r.ID))
		}
		if sums.Self != req.Sums {
			diff = append(diff, fmt.Sprintf("its %s has the sha256 %s, not %s", contract.SumsName, sums.Self, req.Sums))
		}
		if len(diff) == 0 {
			return &Result{DryRun: req.DryRun, Outcome: AlreadyPublished, ReleaseID: p.ID, Tag: p.Tag, Commit: req.Commit, Immutable: p.Immutable, URL: p.URL, Files: release.Listed(p.Assets)}, nil
		}
	case found && on != req.Commit:
		diff = []string{fmt.Sprintf("the remote's tag %s names %q, not %s", r.Tag, on, req.Commit)}
	default:
		return nil, nil
	}
	return nil, failure.New(failure.TagTaken, map[string]any{"tag": r.Tag, "names": on, "release": r.ID, "differences": diff},
		"the tag %s is taken and it is not this release published on %s: %s", r.Tag, req.Commit, strings.Join(diff, "; "))
}

// publicDifferences says how a public release differs from what one
// published from the draft must be: immutable, not a prerelease, its tag
// on the commit, its files exactly the release's, each the one sums
// names. The tag as read: on, found.
func publicDifferences(r github.Release, sums release.Sums, commit, on string, found bool) []string {
	diff := release.Differences(r.Assets, sums)
	if !r.Immutable {
		diff = append(diff, "immutable is false: the release can still be changed")
	}
	if r.Prerelease {
		diff = append(diff, "prerelease is true: GitHub never makes a prerelease the latest")
	}
	if !found || on != commit {
		diff = append(diff, fmt.Sprintf("the remote's tag %s names %q, not %s", r.Tag, on, commit))
	}
	return diff
}

// greenDraftIDs are the draft ids the green draft runs of commit handed
// over.
func greenDraftIDs(ctx context.Context, gh github.GH, commit, tmp string) ([]int64, error) {
	runs, err := gh.Runs(ctx, workflowFile, commit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, r := range runs {
		if r.Path != workflowsDir+workflowFile || r.Event != "workflow_dispatch" || r.DisplayTitle != guard.StageDraft+" "+commit ||
			r.HeadBranch != "main" || r.HeadSHA != commit || r.Status != "completed" || r.Conclusion != "success" {
			continue
		}
		ok, err := machineOnly(ctx, gh, r)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		id, ok, err := handedOver(ctx, gh, r, tmp)
		if err != nil {
			return nil, err
		}
		if ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// machineOnly says whether every attempt of run r was triggered by the
// machine account.
func machineOnly(ctx context.Context, gh github.GH, r github.Run) (bool, error) {
	for n := 1; n <= max(r.Attempt, 1); n++ {
		actor, err := gh.TriggeringActor(ctx, r.ID, n)
		if err != nil {
			return false, err
		}
		if guard.Actor(actor) != nil {
			return false, nil
		}
	}
	return true, nil
}

// handedOver is the draft id run r's unexpired draft-id artifact holds; ok
// is false when it has none, or none that is one id.
func handedOver(ctx context.Context, gh github.GH, r github.Run, tmp string) (int64, bool, error) {
	arts, err := gh.Artifacts(ctx, r.ID, artifactName)
	if err != nil {
		return 0, false, err
	}
	if !slices.ContainsFunc(arts, func(a github.Artifact) bool { return a.Name == artifactName && !a.Expired }) {
		return 0, false, nil
	}
	dir := filepath.Join(tmp, "run-"+strconv.FormatInt(r.ID, 10))
	if err := gh.Download(ctx, r.ID, artifactName, dir); err != nil {
		return 0, false, err
	}
	data, err := os.ReadFile(filepath.Join(dir, artifactFile))
	if err != nil {
		return 0, false, nil
	}
	text := strings.TrimSuffix(string(data), "\n")
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != text {
		return 0, false, nil
	}
	return id, true, nil
}

// draftSums reads the SHA256SUMS of draft d and holds the draft to it: the
// one draft of its tag, on the commit, holding exactly the release's
// files with the server fingerprints SHA256SUMS names.
func draftSums(ctx context.Context, gh github.GH, req Request, rels []github.Release, d github.Release) (release.Sums, error) {
	var diff []string
	if !d.Draft {
		diff = append(diff, fmt.Sprintf("release %d is not a draft", d.ID))
	}
	if n := len(slices.DeleteFunc(slices.Clone(rels), func(r github.Release) bool { return r.Tag != d.Tag })); n != 1 {
		diff = append(diff, fmt.Sprintf("%d releases carry the tag %s, not this draft alone", n, d.Tag))
	}
	if d.Target != req.Commit {
		diff = append(diff, fmt.Sprintf("it targets %q, not %s", d.Target, req.Commit))
	}
	sums, err := sumsOf(ctx, gh, d)
	if err != nil {
		return release.Sums{}, err
	}
	diff = append(diff, release.Differences(d.Assets, sums)...)
	if len(diff) > 0 {
		return release.Sums{}, mismatch(req, diff)
	}
	return sums, nil
}

// sumsOf reads release r's SHA256SUMS from GitHub. None, or one that is
// not of its format, vouches for nothing: release.Differences then names
// every file it does not vouch for.
func sumsOf(ctx context.Context, gh github.GH, r github.Release) (release.Sums, error) {
	a := release.Asset(r.Assets, contract.SumsName)
	if a == nil {
		return release.Sums{Broken: "the release holds no " + contract.SumsName}, nil
	}
	data, err := gh.AssetBytes(ctx, a.ID)
	if err != nil {
		return release.Sums{}, err
	}
	return release.ParseSums(data), nil
}

func mismatch(req Request, diff []string) error {
	return failure.New(failure.DraftMismatch, map[string]any{"draft_id": req.DraftID, "differences": diff},
		"draft %d is not the draft to publish: %s", req.DraftID, strings.Join(diff, "; "))
}

// workflowsSame refuses a commit whose .github/workflows/ differs from main's
// head — by a file's name now or before a rename — or a comparison too
// long for GitHub to list every file of.
func workflowsSame(ctx context.Context, gh github.GH, commit string) error {
	c, err := guard.OnMain(ctx, gh, commit)
	if err != nil {
		return err
	}
	var files []string
	for _, f := range c.Files {
		for _, n := range []string{f.Name, f.Previous} {
			if strings.HasPrefix(n, workflowsDir) && !slices.Contains(files, n) {
				files = append(files, n)
			}
		}
	}
	why := "GitHub refuses the run's token any change of a release whose commit differs from main's head under " + workflowsDir
	switch {
	case len(files) > 0:
		return failure.New(failure.WorkflowsChanged, map[string]any{"files": files}, "%s changed between %s and main's head: %s", strings.Join(files, ", "), commit, why)
	case len(c.Files) >= github.MaxCompareFiles:
		return failure.New(failure.WorkflowsChanged, map[string]any{"files": []string{}, "listed": len(c.Files)},
			"GitHub lists %d files changed between %s and main's head, as many as it lists at all: it cannot show that nothing under %s changed; %s", len(c.Files), commit, workflowsDir, why)
	}
	return nil
}

// publish makes draft d public with one call and judges the outcome by
// the release read back: still a draft is publish_incomplete; not readable
// is publish_indeterminate; public and as it must be — publicDifferences,
// the draft's title and notes, the repository's latest release — is
// published; public and otherwise published_mismatch. Nothing more is
// written after it.
func publish(ctx context.Context, gh github.GH, req Request, d github.Release, sums release.Sums) (Result, error) {
	callErr := gh.Publish(ctx, d.ID, d.Tag)
	details := map[string]any{"release": d.ID}
	if callErr != nil {
		details["call"] = callErr.Error()
	}
	got, err := gh.Release(ctx, d.ID)
	if err != nil {
		details["read_back"] = err.Error()
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"the call making release %d public was made, and the release could not be read back: whether it is public is not known", d.ID)
	}
	if got.Draft {
		return Result{}, failure.New(failure.PublishIncomplete, details, "read back after the call making it public, release %d is a draft", d.ID)
	}
	on, found, err := gh.TagCommit(ctx, got.Tag)
	if err != nil {
		details["read_back"] = err.Error()
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"release %d reads back public, and its tag %s could not be read: whether it is on the commit is not known", d.ID, got.Tag)
	}
	latest, err := gh.Latest(ctx)
	if err != nil {
		details["read_back"] = err.Error()
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"release %d reads back public, and the repository's latest release could not be read: whether it is the latest is not known", d.ID)
	}
	diff := publicDifferences(got, sums, req.Commit, on, found)
	if got.Name != d.Name || got.Body != d.Body {
		diff = append(diff, "its title or notes are not the draft's he was shown")
	}
	if latest.ID != got.ID {
		diff = append(diff, fmt.Sprintf("the repository's latest release is %d, not this one", latest.ID))
	}
	if len(diff) > 0 {
		details["url"], details["differences"] = got.URL, diff
		return Result{}, failure.New(failure.PublishedMismatch, details,
			"read back after the call making it public, %s is public and differs: %s", got, strings.Join(diff, "; "))
	}
	return Result{Outcome: Published, ReleaseID: got.ID, Tag: got.Tag, Commit: req.Commit, Immutable: got.Immutable, URL: got.URL, Files: release.Listed(got.Assets)}, nil
}
