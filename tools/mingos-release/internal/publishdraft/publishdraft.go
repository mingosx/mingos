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
//     the server fingerprints its SHA256SUMS names, its title and notes the
//     fixed page, not a prerelease: else draft_mismatch;
//  5. that SHA256SUMS is the one he saw (its sha256 given): else
//     sums_mismatch;
//  6. nothing under .github/workflows/ changed between the commit and
//     main's head, as GitHub's comparison shows it: else
//     workflows_changed — GitHub refuses the run's token any change of a
//     release on such a commit.
//
// A dry run stops there. Once the call is made nothing more is written: a
// public release is never changed. The outcome stands on four facts read
// back — no longer a draft, immutable, the tag on the commit, the files the
// release's ten as SHA256SUMS names them — the same judgement that
// recognises a release published already; the page (title, notes,
// prerelease, latest) is read and reported, not judged.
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
	"github.com/mingosx/mingos/tools/mingos-release/internal/draft"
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

// Result is what publish-draft reports. Its outcome stands on four facts
// of the release as read (judge); the rest is what the release shows as
// read, which stays editable on a published release and is not judged.
type Result struct {
	DryRun     bool           `json:"dry_run"`
	Outcome    Outcome        `json:"outcome"` // a dry run's: what the run would report
	ReleaseID  int64          `json:"release_id"`
	Tag        string         `json:"tag"`
	Commit     string         `json:"commit"`
	Immutable  bool           `json:"immutable"` // as read: a dry run's is the draft's
	URL        string         `json:"url"`
	Files      []release.File `json:"files"` // as the server reports them
	Title      string         `json:"title"`
	Notes      string         `json:"notes"`
	Prerelease bool           `json:"prerelease"`
	Latest     *bool          `json:"latest"` // whether it is the repository's latest release; null when that could not be read
}

// resultOf is the result for release r as read; latest is what the
// repository's latest release was read as (nil: it could not be read).
func resultOf(req Request, outcome Outcome, r github.Release, latest *github.Release) Result {
	res := Result{DryRun: req.DryRun, Outcome: outcome, ReleaseID: r.ID, Tag: r.Tag, Commit: req.Commit, Immutable: r.Immutable, URL: r.URL,
		Files: release.Listed(r.Assets), Title: r.Name, Notes: r.Body, Prerelease: r.Prerelease}
	if latest != nil {
		is := latest.ID == r.ID
		res.Latest = &is
	}
	return res
}

// latestOf reads the repository's latest release; nil when it cannot be
// read (none yet, or the read failed): it is reported, not judged.
func latestOf(ctx context.Context, gh github.GH) *github.Release {
	l, err := gh.Latest(ctx)
	if err != nil {
		return nil
	}
	return &l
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
	if req.DryRun {
		return resultOf(req, Published, d, latestOf(ctx, gh)), nil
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
		diff = judge(p, sums, req.Commit, on, found)
		if !found {
			diff = append(diff, fmt.Sprintf("the remote has no tag %s for the public release", r.Tag))
		}
		if p.ID != r.ID {
			diff = append(diff, fmt.Sprintf("the public release of %s is %d, not %d", r.Tag, p.ID, r.ID))
		}
		if sums.Self != req.Sums {
			diff = append(diff, fmt.Sprintf("its %s has the sha256 %s, not %s", contract.SumsName, sums.Self, req.Sums))
		}
		if len(diff) == 0 {
			res := resultOf(req, AlreadyPublished, p, latestOf(ctx, gh))
			return &res, nil
		}
	case found && on != req.Commit:
		diff = []string{fmt.Sprintf("the remote's tag %s names %q, not %s", r.Tag, on, req.Commit)}
	default:
		return nil, nil
	}
	return nil, failure.New(failure.TagTaken, map[string]any{"tag": r.Tag, "names": on, "release": r.ID, "differences": diff},
		"the tag %s is taken and it is not this release published on %s: %s", r.Tag, req.Commit, strings.Join(diff, "; "))
}

// judge says how a public release falls short of one published from the
// draft, on the four facts that cannot be put right on it once it is
// public: immutable, its tag on the commit, its files exactly the
// release's, each the one sums names (no longer a draft is the caller's).
// The one judgement for a release this run made public and for one found
// public already. The tag as read: on, found — a tag that is not there is
// not judged here: right after the call that made the release public it
// proves nothing yet (publish reports it indeterminate), on a release
// found public it is a tag missing (taken refuses it).
func judge(r github.Release, sums release.Sums, commit, on string, found bool) []string {
	diff := release.Differences(r.Assets, sums)
	if !r.Immutable {
		diff = append(diff, "immutable is false: the release can still be changed")
	}
	if found && on != commit {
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
// files with the server fingerprints SHA256SUMS names; and to the page he
// was shown — the fixed template's title and notes, not a prerelease
// (GitHub never makes one the latest). The page is judged here, before the
// call, since a published release's page is not judged after it.
func draftSums(ctx context.Context, gh github.GH, req Request, rels []github.Release, d github.Release) (release.Sums, error) {
	var diff []string
	if !d.Draft {
		diff = append(diff, fmt.Sprintf("release %d is not a draft", d.ID))
	}
	if page := draft.Page(d.Tag, req.Commit); d.Name != page.Title || d.Body != page.Notes {
		diff = append(diff, "its title or notes are not the fixed page of the draft (draft's template for "+d.Tag+" on "+req.Commit+")")
	}
	if d.Prerelease {
		diff = append(diff, "it is marked a prerelease, which GitHub never makes the latest")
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
// the release read back: still a draft is publish_incomplete; public and
// otherwise than judge requires is published_mismatch; not readable, or
// public as judge requires but its tag not readable or not there yet, is
// publish_indeterminate (a rerun reads it again); public, as judge
// requires, its tag on the commit, is published. Its
// title, notes, prerelease mark and whether it is the latest are read and
// reported, not judged: they stay editable on the published release.
// Nothing more is written after the call.
func publish(ctx context.Context, gh github.GH, req Request, d github.Release, sums release.Sums) (Result, error) {
	callErr := gh.Publish(ctx, d.ID, d.Tag)
	details := map[string]any{"release": d.ID}
	if callErr != nil {
		details["call"] = callErr.Error()
	}
	got, err := gh.Release(ctx, d.ID)
	if err != nil {
		details["read_back"], details["unread"] = err.Error(), "release"
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"the call making release %d public was made, and the release could not be read back: whether it is public is not known", d.ID)
	}
	if got.Draft {
		return Result{}, failure.New(failure.PublishIncomplete, details, "read back after the call making it public, release %d is a draft", d.ID)
	}
	on, found, tagErr := gh.TagCommit(ctx, got.Tag)
	details["url"] = got.URL
	// The files and immutable are judged whether the tag could be read or
	// not: an unread tag (an error, or none yet) is judged as no tag.
	if diff := judge(got, sums, req.Commit, on, found && tagErr == nil); len(diff) > 0 {
		details["differences"] = diff
		return Result{}, failure.New(failure.PublishedMismatch, details,
			"read back after the call making it public, %s is public and differs: %s", got, strings.Join(diff, "; "))
	}
	switch {
	case tagErr != nil:
		details["read_back"], details["unread"] = tagErr.Error(), "tag"
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"release %d reads back public with its files and immutable as published, and its tag %s could not be read: whether it is on the commit is not known", d.ID, got.Tag)
	case !found:
		details["unread"] = "tag"
		return Result{}, failure.New(failure.PublishIndeterminate, details,
			"release %d reads back public with its files and immutable as published, and the remote has no tag %s yet: whether GitHub makes it on the commit is not known", d.ID, got.Tag)
	}
	return resultOf(req, Published, got, latestOf(ctx, gh)), nil
}
