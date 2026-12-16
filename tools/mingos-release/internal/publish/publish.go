// Package publish carries out the release tool's two commands: build puts
// a commit's release into the fixed release directory; publish puts main's
// head on GitHub's release page — a draft first, every server fingerprint
// checked, only then public and the latest.
//
// What may be published is decided before anything is written: local main
// is the remote's main, the commit is its head, the token is the machine
// account's, the verdict passed, the build holds nothing it may not, the
// tag is free or already on the commit, no release for the tag is public
// and different. A dry run goes exactly as far and reports what the run
// would write; a run does it. A run stopped half way leaves a draft, which
// the next run takes over: what it holds right is kept, the rest replaced.
package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/tools/mingos-release/internal/build"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
	"github.com/mingosx/mingos/tools/mingos-release/internal/repo"
)

// verdictLimit bounds the verdict: every test of every tier of the module.
const verdictLimit = time.Hour

// Env is everything the commands use, read by the entry and handed down.
type Env struct {
	Git      repo.Git    // git in the main checkout
	Build    build.Tools // go and the environment in the clone
	GH       github.GH
	Input    build.Input // what the build checks against (its Commit is set here)
	CloneEnv []string    // the environment of git in the clone
	Tmp      string      // a directory of this run's own, removed after it
	trace    *Trace      // what a publish wrote on GitHub and read of the release
}

// Trace is what one publish did on GitHub, as far as it got: every write
// call it made, in order, and the release as it last read it. Every error
// of a publish carries it, so what is said about GitHub after a failure
// rests on what this run did and read, never on where the run stopped.
type Trace struct {
	Wrote []string     `json:"wrote"`        // each write call: what it asked, and "failed" when gh said so
	Read  *ReleaseRead `json:"release_read"` // null: this run did not read the release
}

// ReleaseRead is the release for the tag as this run last read it.
type ReleaseRead struct {
	Found bool   `json:"found"` // false: no release carried the tag
	ID    int64  `json:"id,omitempty"`
	Draft bool   `json:"draft"`
	Tag   string `json:"tag,omitempty"`
	URL   string `json:"url,omitempty"`
}

func (t *Trace) wrote(call string, err error) {
	if err != nil {
		call += " (failed)"
	}
	t.Wrote = append(t.Wrote, call)
}

func (t *Trace) read(r *github.Release) {
	if r == nil {
		t.Read = &ReleaseRead{}
		return
	}
	t.Read = &ReleaseRead{Found: true, ID: r.ID, Draft: r.Draft, Tag: r.Tag, URL: r.URL}
}

// Built is what build reports.
type Built struct {
	Commit string       `json:"commit"`
	Tag    string       `json:"tag"`
	Dir    string       `json:"dir"`
	Files  []build.File `json:"files"`
}

// Build builds the commit name names and puts its release in place of the
// release directory dir, wholly: the old directory is replaced only once
// the new one is complete and checked.
func Build(ctx context.Context, e Env, name, dir string) (Built, error) {
	commit, err := e.Git.Resolve(ctx, name)
	if err != nil {
		return Built{}, err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Built{}, failure.IO("making", parent, err)
	}
	staging, err := os.MkdirTemp(parent, ".release-new-")
	if err != nil {
		return Built{}, failure.IO("making a directory in", parent, err)
	}
	defer os.RemoveAll(staging) // gone once renamed into place; what is left of a failed build otherwise
	clone, err := e.clone(ctx, commit)
	if err != nil {
		return Built{}, err
	}
	r, err := build.Build(ctx, e.Build, e.input(commit), clone, staging)
	if err != nil {
		return Built{}, err
	}
	if err := os.Chmod(staging, 0o755); err != nil {
		return Built{}, failure.IO("opening up", staging, err)
	}
	if err := replaceDir(staging, dir); err != nil {
		return Built{}, err
	}
	return Built{Commit: r.Commit, Tag: r.Tag, Dir: dir, Files: r.Files}, nil
}

// replaceDir puts dir new in place of dir old. Two renames: the old one
// aside (into a fresh .release-old-* beside it: a directory is not renamed
// onto another, even an empty one, on every system), then the new one in.
// Between them old is missing; a run killed there leaves the old release
// in .release-old-*, and a second rename that fails puts it back.
func replaceDir(new, old string) error {
	holder, err := os.MkdirTemp(filepath.Dir(old), ".release-old-")
	if err != nil {
		return failure.IO("making a directory beside", old, err)
	}
	aside := filepath.Join(holder, filepath.Base(old))
	moved := true
	if err := os.Rename(old, aside); errors.Is(err, fs.ErrNotExist) {
		moved = false
	} else if err != nil {
		_ = os.Remove(holder)
		return failure.IO("moving aside", old, err)
	}
	if err := os.Rename(new, old); err != nil {
		if moved {
			if back := os.Rename(aside, old); back != nil {
				return failure.IO("renaming into place (the old release is left at "+aside+")", old, err)
			}
		}
		_ = os.Remove(holder)
		return failure.IO("renaming into place", old, err)
	}
	_ = os.RemoveAll(holder) // the new release is in place; what cannot be removed stays beside, as after a kill between the renames
	return nil
}

// clone makes the run's clean clone of the main checkout at commit, where
// the verdict runs and the release is built.
func (e Env) clone(ctx context.Context, commit string) (string, error) {
	clone := filepath.Join(e.Tmp, "clone")
	return clone, e.Git.Clone(ctx, e.CloneEnv, clone, commit)
}

func (e Env) input(commit string) build.Input {
	in := e.Input
	in.Commit = commit
	return in
}

// When a published_mismatch was read (its details.read).
const (
	readBeforeWriting   = "before_any_write"
	readAfterPublishing = "after_the_publishing_call"
)

// Outcome is how a publish ended.
type Outcome string

const (
	Published        Outcome = "published"
	AlreadyPublished Outcome = "already_published"
)

// Plan is what a run writes on GitHub: the draft it takes over (none: it
// creates one), the assets of that draft it keeps and deletes, the files it
// uploads.
type Plan struct {
	Draft  *DraftRef `json:"draft"`
	Keep   []string  `json:"keep"`
	Delete []string  `json:"delete"`
	Upload []string  `json:"upload"`
}

// DraftRef names a draft taken over.
type DraftRef struct {
	ID     int64  `json:"id"`
	Target string `json:"target"`
}

// Result is what publish reports.
type Result struct {
	DryRun  bool         `json:"dry_run"`
	Outcome Outcome      `json:"outcome"` // a dry run's: what the run would report
	Commit  string       `json:"commit"`
	Tag     string       `json:"tag"`
	Title   string       `json:"title"`
	Notes   string       `json:"notes"`
	URL     string       `json:"url,omitempty"`  // the release page; none before it exists
	Plan    *Plan        `json:"plan,omitempty"` // a dry run's, when there is anything to write
	Files   []build.File `json:"files"`
}

// Publish publishes the commit name names, or with dryRun says what that
// would write. An error carries the run's Trace.
func Publish(ctx context.Context, e Env, name string, dryRun bool) (Result, error) {
	e.trace = &Trace{Wrote: []string{}}
	res, err := e.publish(ctx, name, dryRun)
	var f *failure.Error
	if errors.As(err, &f) {
		f.Run = e.trace
	}
	return res, err
}

func (e Env) publish(ctx context.Context, name string, dryRun bool) (Result, error) {
	commit, err := e.premises(ctx, name)
	if err != nil {
		return Result{}, err
	}
	clone, err := e.clone(ctx, commit)
	if err != nil {
		return Result{}, err
	}
	if err := e.verdict(ctx, clone, commit); err != nil {
		return Result{}, err
	}
	out := filepath.Join(e.Tmp, "release")
	if err := os.Mkdir(out, 0o755); err != nil {
		return Result{}, failure.IO("making", out, err)
	}
	rel, err := build.Build(ctx, e.Build, e.input(commit), clone, out)
	if err != nil {
		return Result{}, err
	}
	tagged, err := e.tagFree(ctx, rel)
	if err != nil {
		return Result{}, err
	}
	page := pageOf(rel)
	res := Result{DryRun: dryRun, Outcome: Published, Commit: rel.Commit, Tag: rel.Tag, Title: page.Title, Notes: page.Notes, Files: rel.Files}
	rels, err := e.GH.Releases(ctx, rel.Tag)
	if err != nil {
		return Result{}, err
	}
	draft, plan, done, err := decide(rel, tagged, rels)
	e.trace.read(readOf(rels))
	switch {
	case err != nil:
		return Result{}, err
	case done != nil:
		res.Outcome, res.URL = AlreadyPublished, done.URL
		return res, nil
	case dryRun:
		res.Plan = &plan
		if draft != nil {
			res.URL = draft.URL
		}
		return res, nil
	}
	res.URL, err = e.write(ctx, rel, page, draft, plan)
	return res, err
}

// premises checks what needs no build: the commit is known, local main is
// the remote's main, the commit is its head, the token is the machine
// account's. It returns the commit's full id.
func (e Env) premises(ctx context.Context, name string) (string, error) {
	commit, err := e.Git.Resolve(ctx, name)
	if err != nil {
		return "", err
	}
	local, err := e.Git.LocalMain(ctx)
	if err != nil {
		return "", err
	}
	remote, err := e.Git.RemoteMain(ctx)
	if err != nil {
		return "", err
	}
	if local != remote || local == "" {
		return "", failure.New(failure.MainOutOfSync, map[string]string{"local": local, "remote": remote},
			"local %s is %q and the remote's is %q: only a main both agree on is published", repo.Main, local, remote)
	}
	if commit != local {
		return "", failure.New(failure.NotMainHead, map[string]string{"commit": commit, "main": local},
			"%s is not %s's head %s", commit, repo.Main, local)
	}
	login, err := e.GH.Account(ctx)
	if err != nil {
		return "", err
	}
	if login != github.MachineLogin {
		return "", failure.New(failure.WrongAccount, map[string]string{"login": login, "want": github.MachineLogin},
			"the token in GH_TOKEN belongs to %s, not to the machine account %s: a release is published only as the machine account", login, github.MachineLogin)
	}
	return commit, nil
}

// verdict runs the verdict on commit in clone, its clean checkout: go
// tool mingos-test verdict, which recognises a pass recorded for the
// commit's content or runs every test.
func (e Env) verdict(ctx context.Context, clone, commit string) error {
	args := []string{"tool", "mingos-test", "verdict", commit}
	r, err := proc.Run(ctx, proc.Cmd{Path: e.Build.Go, Args: args, Env: e.Build.Env, Dir: clone, Limit: verdictLimit})
	if err != nil {
		return failure.New(failure.VerdictFailed, map[string]any{"args": args, "error": err.Error()}, "go %s: %v", strings.Join(args, " "), err)
	}
	if r.Exit == 0 {
		return nil
	}
	details := map[string]any{"exit": r.Exit}
	if json.Valid(r.Stdout) {
		details["verdict"] = json.RawMessage(r.Stdout)
	} else {
		details["stderr"] = strings.TrimSpace(string(r.Stderr))
	}
	return failure.New(failure.VerdictFailed, details, "go tool mingos-test verdict %s exited %d: the commit did not pass", commit, r.Exit)
}

// tagFree checks the remote's tag: absent, or on the commit. It returns
// the commit the tag names, "" when there is none.
func (e Env) tagFree(ctx context.Context, rel build.Release) (string, error) {
	on, err := e.Git.RemoteTag(ctx, rel.Tag)
	if err != nil {
		return "", err
	}
	if on != "" && on != rel.Commit {
		return "", failure.New(failure.TagTaken, map[string]string{"tag": rel.Tag, "names": on, "commit": rel.Commit},
			"the remote's tag %s names %s, not %s", rel.Tag, on, rel.Commit)
	}
	return on, nil
}

// decide judges the releases of the tag (tagged: the commit the remote's
// tag names): a public one that holds the build is done, one that does not
// is refused; otherwise the draft to take over (nil: none, one is created)
// and what to do with its assets.
func decide(rel build.Release, tagged string, rels []github.Release) (*github.Release, Plan, *github.Release, error) {
	var drafts []github.Release
	for _, r := range rels {
		if r.Draft {
			drafts = append(drafts, r)
			continue
		}
		diff := planFor(&r, rel).differences(rel)
		if tagged != rel.Commit {
			diff = append(diff, fmt.Sprintf("the remote has no tag %s", rel.Tag))
		}
		if len(diff) > 0 {
			return nil, Plan{}, nil, failure.New(failure.PublishedMismatch, map[string]any{"release": r.ID, "url": r.URL, "read": readBeforeWriting, "differences": diff},
				"read before any write, %s is public and differs from the build of %s: %s", r, rel.Commit, strings.Join(diff, "; "))
		}
		return nil, Plan{}, &r, nil
	}
	if len(drafts) > 1 {
		var ids []int64
		for _, d := range drafts {
			ids = append(ids, d.ID)
		}
		return nil, Plan{}, nil, failure.New(failure.SeveralDrafts, map[string]any{"tag": rel.Tag, "drafts": ids},
			"%d drafts carry the tag %s; gh would upload to one of them, which one is undefined", len(drafts), rel.Tag)
	}
	if len(drafts) == 0 {
		return nil, planFor(nil, rel), nil, nil
	}
	return &drafts[0], planFor(&drafts[0], rel), nil, nil
}

// planFor sorts a release's assets against the build: an asset is kept
// when the build has a file of its name and GitHub holds it whole with
// that file's size and fingerprint; every other asset is deleted; every
// file not kept is uploaded.
func planFor(r *github.Release, rel build.Release) Plan {
	p := Plan{Keep: []string{}, Delete: []string{}, Upload: []string{}}
	if r == nil {
		for _, f := range rel.Files {
			p.Upload = append(p.Upload, f.Name)
		}
		return p
	}
	p.Draft = &DraftRef{ID: r.ID, Target: r.Target}
	for _, a := range r.Assets {
		if right(a, rel) && !slices.Contains(p.Keep, a.Name) {
			p.Keep = append(p.Keep, a.Name)
		} else {
			p.Delete = append(p.Delete, a.Name)
		}
	}
	for _, f := range rel.Files {
		if !slices.Contains(p.Keep, f.Name) {
			p.Upload = append(p.Upload, f.Name)
		}
	}
	return p
}

func right(a github.Asset, rel build.Release) bool {
	i := slices.IndexFunc(rel.Files, func(f build.File) bool { return f.Name == a.Name })
	return i >= 0 && a.State == "uploaded" && a.Size == rel.Files[i].Size && a.SHA256() == rel.Files[i].SHA256
}

// differences says how a release's assets, sorted by plan, differ from
// the build; none when they hold exactly its files.
func (p Plan) differences(rel build.Release) []string {
	var out []string
	for _, n := range p.Delete {
		out = append(out, n+" is not as built (another file, fingerprint or size, missing fingerprint, upload not whole, or held twice)")
	}
	for _, n := range p.Upload {
		out = append(out, n+" is missing")
	}
	return out
}

// write carries out plan and publishes: the draft created or brought up to
// date, its wrong assets deleted, the missing files uploaded, every asset
// read back and held to the build, the tag checked once more, then public
// and the latest; read back again. It returns the release page.
func (e Env) write(ctx context.Context, rel build.Release, page github.Page, draft *github.Release, plan Plan) (string, error) {
	var d github.Release
	var err error
	switch {
	case draft == nil:
		d, err = e.GH.CreateDraft(ctx, rel.Tag, page)
		call := "create a draft for " + rel.Tag
		if err == nil {
			call += fmt.Sprintf(" → release %d", d.ID)
		}
		e.trace.wrote(call, err)
		if err != nil {
			return "", err
		}
	case draft.Name != page.Title || draft.Body != page.Notes || draft.Target != page.Target || draft.Prerelease:
		d = *draft
		err := e.GH.UpdateDraft(ctx, d.ID, rel.Tag, page)
		e.trace.wrote(fmt.Sprintf("update draft %d (tag, target, title, notes)", d.ID), err)
		if err != nil {
			return "", err
		}
	default:
		d = *draft
	}
	for _, a := range d.Assets {
		if slices.Contains(plan.Delete, a.Name) {
			err := e.GH.DeleteAsset(ctx, a.ID)
			e.trace.wrote(fmt.Sprintf("delete asset %d (%s) of draft %d", a.ID, a.Name, d.ID), err)
			if err != nil {
				return "", err
			}
		}
	}
	var paths []string
	for _, f := range rel.Files {
		if slices.Contains(plan.Upload, f.Name) {
			paths = append(paths, rel.Path(f))
		}
	}
	if len(paths) > 0 {
		err := e.GH.Upload(ctx, rel.Tag, paths)
		e.trace.wrote(fmt.Sprintf("upload %d files to the draft of %s: %s", len(paths), rel.Tag, strings.Join(plan.Upload, ", ")), err)
		if err != nil {
			return "", incomplete(rel, "an upload failed", err)
		}
	}
	got, err := e.GH.Get(ctx, d.ID)
	if err != nil {
		return "", err
	}
	e.trace.read(&got)
	if diff := pageDifferences(got, rel, page); len(diff) > 0 {
		return "", failure.New(failure.PublishIncomplete, map[string]any{"release": d.ID, "url": got.URL, "differences": diff},
			"read back before the call making it public, release %d is not what is to be published: %s; the run made no such call", d.ID, strings.Join(diff, "; "))
	}
	if _, err := e.tagFree(ctx, rel); err != nil {
		return "", err
	}
	return e.makePublic(ctx, d.ID, rel)
}

// makePublic makes the draft id public and judges the outcome by reading
// the release back — never by the call's reply, which can be lost after
// the call took effect: public and as built is published; still a draft
// is publish_incomplete; not readable is publish_indeterminate. Once the
// call is made nothing more is written: a public release is never changed.
func (e Env) makePublic(ctx context.Context, id int64, rel build.Release) (string, error) {
	callErr := e.GH.Publish(ctx, id, rel.Tag)
	e.trace.wrote(fmt.Sprintf("make release %d public on %s, the latest", id, rel.Tag), callErr)
	details := map[string]any{"release": id}
	if callErr != nil {
		details["call"] = callErr.Error()
	}
	got, err := e.GH.Get(ctx, id)
	if err != nil {
		details["read_back"] = err.Error()
		return "", failure.New(failure.PublishIndeterminate, details,
			"the call making release %d public was made, and the release could not be read back: whether it is public is not known", id)
	}
	e.trace.read(&got)
	if got.Draft {
		details["url"] = got.URL
		return "", failure.New(failure.PublishIncomplete, details,
			"read back after the call making it public, release %d is a draft", id)
	}
	return got.URL, e.published(ctx, got, rel)
}

// pageDifferences says how a draft, read back, differs from what is to be
// published: on the tag, targeting the commit, still a draft, the page's
// title and notes, the assets as built.
func pageDifferences(got github.Release, rel build.Release, page github.Page) []string {
	diff := planFor(&got, rel).differences(rel)
	if got.Tag != rel.Tag {
		diff = append(diff, fmt.Sprintf("it carries the tag %q, not %s", got.Tag, rel.Tag))
	}
	if got.Target != page.Target {
		diff = append(diff, fmt.Sprintf("it targets %q, not %s", got.Target, page.Target))
	}
	if !got.Draft {
		diff = append(diff, "it is no longer a draft")
	}
	if got.Name != page.Title || got.Body != page.Notes || got.Prerelease {
		diff = append(diff, "its title, notes or prerelease mark are not the release's")
	}
	return diff
}

func incomplete(rel build.Release, what string, err error) error {
	details := map[string]any{"tag": rel.Tag}
	var f *failure.Error
	if errors.As(err, &f) {
		details["gh"] = f.Details
	}
	return failure.New(failure.PublishIncomplete, details, "%s: %v; the run made no call to make the release public", what, err)
}

// published holds the release this run made public, as read back, to the
// build: on the tag, its assets the build's, the remote's tag on the
// commit. It is public whatever this says, and is not changed further.
func (e Env) published(ctx context.Context, pub github.Release, rel build.Release) error {
	diff := planFor(&pub, rel).differences(rel)
	if pub.Tag != rel.Tag {
		diff = append(diff, fmt.Sprintf("it carries the tag %q, not %s", pub.Tag, rel.Tag))
	}
	on, err := e.Git.RemoteTag(ctx, rel.Tag)
	switch {
	case err != nil && len(diff) > 0:
		diff = append(diff, fmt.Sprintf("the remote's tag %s could not be read: %v", rel.Tag, err))
	case err != nil:
		return failure.New(failure.PublishIndeterminate, map[string]any{"release": pub.ID, "url": pub.URL, "read_back": err.Error()},
			"%s reads back public and as built, and the remote's tag %s could not be read: whether it names the commit is not known", pub, rel.Tag)
	case on != rel.Commit:
		diff = append(diff, fmt.Sprintf("the remote's tag %s names %q, not the commit", rel.Tag, on))
	}
	if len(diff) > 0 {
		return failure.New(failure.PublishedMismatch, map[string]any{"release": pub.ID, "url": pub.URL, "read": readAfterPublishing, "differences": diff},
			"read back after this run's call making it public, %s is public and differs from the build: %s", pub, strings.Join(diff, "; "))
	}
	return nil
}

// pageOf is the release page of rel: a fixed template — the version, the
// commit, that it is an early version without a signature, and README.
// Nothing in it comes from the commit's author or message.
func pageOf(rel build.Release) github.Page {
	notes := fmt.Sprintf(`mingos %[1]s, built from commit %[2]s.

An early version without a signature: SHA256SUMS lets you check that a download is not damaged, not that nobody swapped it. How to install without the plugin and check the download: README, https://github.com/%[3]s#readme

早期版本，没有签名：SHA256SUMS 只能核对下载有没有损坏，核对不了有没有被人掉包。不经插件怎么装、怎么核对下载，见 README：https://github.com/%[3]s#readme
`, rel.Tag, rel.Commit, github.Repo)
	return github.Page{Title: "mingos " + rel.Tag, Notes: notes, Target: rel.Commit}
}

// readOf is the release gh acts on for the tag among rels: the public one,
// else the first draft; nil when none carries it.
func readOf(rels []github.Release) *github.Release {
	for i := range rels {
		if !rels[i].Draft {
			return &rels[i]
		}
	}
	if len(rels) > 0 {
		return &rels[0]
	}
	return nil
}
