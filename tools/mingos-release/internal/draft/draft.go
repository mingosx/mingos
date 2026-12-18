// Package draft makes the draft of a release on GitHub, the one he is
// shown and the one later made public: it never makes anything public
// and never marks a release the latest; GitHub makes the tag only when
// the draft is published.
//
// In this order, every read before the first write: the release directory
// is the release's files SHA256SUMS vouches for; the tag is free — not on
// the remote, carried by no public release; then every draft of the tag
// is deleted, one draft is created on the full commit with the fixed page,
// the files are uploaded, and the draft is read back: each file must be
// there whole, its server fingerprint the one SHA256SUMS names, and its
// title and notes the fixed page as written — what publish-draft requires
// of it before making it public. A run stopped half way leaves a draft
// the next run deletes first.
package draft

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
	"github.com/mingosx/mingos/tools/mingos-release/internal/release"
)

// Result is what draft reports.
type Result struct {
	Commit  string         `json:"commit"`
	Tag     string         `json:"tag"`
	DraftID int64          `json:"draft_id"`
	URL     string         `json:"url"`
	Files   []release.File `json:"files"` // the draft's files as the server reports them
}

// Make makes the draft of the release in the directory from, on commit
// (40 hex digits), for tag.
func Make(ctx context.Context, gh github.GH, commit, tag, from string) (Result, error) {
	dir, err := release.Read(from)
	if err != nil {
		return Result{}, err
	}
	drafts, err := free(ctx, gh, tag)
	if err != nil {
		return Result{}, err
	}
	for _, id := range drafts {
		if err := gh.DeleteRelease(ctx, id); err != nil {
			return Result{}, err
		}
	}
	d, err := gh.CreateDraft(ctx, tag, commit, Page(tag, commit))
	if err != nil {
		return Result{}, err
	}
	var paths []string
	for _, f := range dir.Files {
		paths = append(paths, filepath.Join(dir.Path, f.Name))
	}
	if err := gh.Upload(ctx, tag, paths); err != nil {
		return Result{}, err
	}
	got, err := gh.Release(ctx, d.ID)
	if err != nil {
		return Result{}, err
	}
	diff := append([]string{}, release.Differences(got.Assets, dir.Sums)...) // a list even when empty
	if !got.Draft || got.Tag != tag || got.Target != commit {
		diff = append(diff, fmt.Sprintf("it reads back draft %v, tag %q, target %q; want a draft of %s on %s", got.Draft, got.Tag, got.Target, tag, commit))
	}
	page := pageDifferences(got, Page(tag, commit))
	if len(diff)+len(page) > 0 {
		e := failure.New(failure.DraftUnverified, map[string]any{"draft_id": d.ID, "url": got.URL, "differences": diff, "page": page},
			"draft %d read back does not prove the release: %d differences of its files, %d of its page; it is left a draft", d.ID, len(diff), len(page))
		if len(page) > 0 {
			// Not what a rerun puts right: GitHub keeps the page this way
			// for every draft made with it.
			e.Hint = "GitHub stores the page otherwise than the fixed template (details.page: what it stored, what was sent): running the draft stage again fails the same way; change the template or how it is sent (tools/mingos-release/internal/draft, Page), commit, and draft that commit"
		}
		return Result{}, e
	}
	return Result{Commit: commit, Tag: tag, DraftID: d.ID, URL: got.URL, Files: release.Listed(got.Assets)}, nil
}

// pageDifferences says how the page of release r, read back, differs from
// the page p it was created with, byte for byte: the title, the notes and
// the prerelease mark, each with what GitHub stored and what was sent.
func pageDifferences(r github.Release, p github.Page) []map[string]any {
	out := []map[string]any{} // a list even when empty
	if r.Name != p.Title {
		out = append(out, map[string]any{"field": "title", "stored": r.Name, "sent": p.Title})
	}
	if r.Body != p.Notes {
		out = append(out, map[string]any{"field": "notes", "stored": r.Body, "sent": p.Notes})
	}
	if r.Prerelease {
		out = append(out, map[string]any{"field": "prerelease", "stored": true, "sent": false})
	}
	return out
}

// free checks that tag is free — not on the remote, carried by no public
// release — and returns the ids of the drafts carrying it.
func free(ctx context.Context, gh github.GH, tag string) ([]int64, error) {
	on, found, err := gh.TagCommit(ctx, tag)
	if err != nil {
		return nil, err
	}
	if found {
		return nil, failure.New(failure.TagTaken, map[string]string{"tag": tag, "names": on},
			"the remote holds the tag %s already (on %q): a draft is made only of a tag no release has used", tag, on)
	}
	rels, err := gh.Releases(ctx)
	if err != nil {
		return nil, err
	}
	var drafts []int64
	for _, r := range rels {
		switch {
		case r.Tag != tag:
		case !r.Draft:
			return nil, failure.New(failure.TagTaken, map[string]any{"tag": tag, "release": r.ID, "url": r.URL},
				"%s is public: a published version is never released again", r)
		default:
			drafts = append(drafts, r.ID)
		}
	}
	slices.Sort(drafts)
	return drafts, nil
}

// Page is the release page of tag on commit: a fixed template — the
// version, the commit, where to read how to install and check it. Nothing
// in it comes from the commit's author or message.
func Page(tag, commit string) github.Page {
	notes := fmt.Sprintf(`mingos %[1]s, built from commit %[2]s by this repository's release workflow.

Every file comes with an attestation of the repository, workflow and commit it was built from. How to install without the plugin, and how to check the files: README, https://github.com/%[3]s#readme

mingos %[1]s，由本仓库的发版工作流从提交 %[2]s 编出。每个文件都带来源证明（哪个仓库、哪个工作流、哪个提交编出）。不经插件怎么装、怎么核对文件，见 README：https://github.com/%[3]s#readme
`, tag, commit, github.Repo)
	return github.Page{Title: tag, Notes: notes}
}
