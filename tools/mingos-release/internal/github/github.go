// Package github is what the release tool asks of GitHub, through gh, on
// the hosted release path: reads of the repository's releases, tags,
// workflow runs, checks and comparisons, and the writes of a draft and of
// its publishing. Every call names the repository; gh takes the token from
// GH_TOKEN in its environment, never from an argument. Every write call is
// recorded in the GH's trace, as it was asked, whether gh reported it done
// or not.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
)

// Repo is the repository releases are published in.
const Repo = "mingosx/mingos"

// MachineLogin is the studio's machine account: the only account that may
// trigger, or rerun, a run of the release workflow. It is the identity the
// public run pages show anyway.
const MachineLogin = "mupenzibosco-glitch"

// The bounds: one API call; one upload of every file of a release; one
// download of a run's artifact.
const (
	apiLimit      = 2 * time.Minute
	uploadLimit   = 30 * time.Minute
	downloadLimit = 5 * time.Minute
)

// GH is gh bound to its environment.
type GH struct {
	Path  string   // the gh binary
	Env   []string // its environment, GH_TOKEN in it
	Dir   string   // its working directory
	Trace *Trace   // where the write calls go
}

// Trace is what one run wrote on GitHub, as far as it got: every write
// call it made, in order. It says nothing of where a release stands — a
// call gh reported as failed may still have taken effect.
type Trace struct {
	Wrote []string `json:"wrote"` // each write call: what it asked, marked when gh reported a failure
}

// FailedMark ends a write call gh reported as failed.
const FailedMark = "(gh reported a failure; that alone does not say it took no effect)"

// NewTrace is the trace of a run that has written nothing on GitHub yet.
func NewTrace() *Trace { return &Trace{Wrote: []string{}} }

func (g GH) wrote(call string, err error) {
	if err != nil {
		call += " " + FailedMark
	}
	g.Trace.Wrote = append(g.Trace.Wrote, call)
}

// Asset is one file of a release as GitHub keeps it.
type Asset struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Size   int64   `json:"size"`
	Digest *string `json:"digest"` // "sha256:<hex>"; nil when GitHub reports none
	State  string  `json:"state"`  // "uploaded" once the upload is whole
}

// SHA256 is the hex of the asset's digest; "" when it has none or one of
// another kind.
func (a Asset) SHA256() string {
	if a.Digest == nil {
		return ""
	}
	hex, ok := strings.CutPrefix(*a.Digest, "sha256:")
	if !ok {
		return ""
	}
	return hex
}

// Release is a release as GitHub keeps it.
type Release struct {
	ID         int64   `json:"id"`
	Tag        string  `json:"tag_name"`
	Target     string  `json:"target_commitish"`
	Name       string  `json:"name"`
	Body       string  `json:"body"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Immutable  bool    `json:"immutable"`
	URL        string  `json:"html_url"`
	Assets     []Asset `json:"assets"`
}

// call runs gh with args and returns its stdout, or the error object for
// a gh that failed.
func (g GH) call(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	r, err := proc.Run(ctx, proc.Cmd{Path: g.Path, Args: args, Env: g.Env, Dir: g.Dir, Limit: limit})
	if err != nil {
		return nil, failure.New(failure.GitHubFailed, map[string]any{"args": args, "error": err.Error()}, "gh %s: %v", strings.Join(args, " "), err)
	}
	if r.Exit != 0 {
		details := map[string]any{"args": args, "exit": r.Exit, "stderr": strings.TrimSpace(string(r.Stderr))}
		if body := bytes.TrimSpace(r.Stdout); json.Valid(body) && len(body) > 0 {
			details["body"] = json.RawMessage(body)
		}
		line, _, _ := strings.Cut(strings.TrimSpace(string(r.Stderr)), "\n")
		return nil, &callError{failure.New(failure.GitHubFailed, details, "gh %s exited %d: %s", strings.Join(args, " "), r.Exit, line), status(r.Stdout)}
	}
	return r.Stdout, nil
}

// callError is a gh call that failed, with the HTTP status GitHub's error
// body gave (0 when there was none).
type callError struct {
	err    *failure.Error
	status int
}

func (e *callError) Error() string { return e.err.Error() }
func (e *callError) Unwrap() error { return e.err }

// status reads the "status" GitHub puts in an error body ("404"); 0 when
// the body has none.
func status(body []byte) int {
	var b struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(bytes.TrimSpace(body), &b) != nil {
		return 0
	}
	n, _ := strconv.Atoi(b.Status)
	return n
}

// notFound says whether err is GitHub's 404.
func notFound(err error) bool {
	var c *callError
	return errors.As(err, &c) && c.status == 404
}

// get reads an endpoint of the repository and decodes the answer into v.
func (g GH) get(ctx context.Context, v any, endpoint string) error {
	args := []string{"api", "--method", "GET", "repos/" + Repo + "/" + endpoint}
	out, err := g.call(ctx, apiLimit, args...)
	if err != nil {
		return err
	}
	return decode(args, out, v)
}

// pages reads every page of a list endpoint (--paginate prints each page
// as a JSON value of its own) and hands each to add.
func (g GH) pages(ctx context.Context, endpoint string, add func(dec *json.Decoder) error) error {
	args := []string{"api", "--method", "GET", "--paginate", "repos/" + Repo + "/" + endpoint}
	out, err := g.call(ctx, apiLimit, args...)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		err := add(dec)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return failure.New(failure.GitHubFailed, map[string]any{"args": args, "error": err.Error()}, "gh %s: the answer is not what GitHub sends: %v", strings.Join(args, " "), err)
		}
	}
}

// write sends a write call with the given method and fields, records it in
// the trace as what, and decodes the answer into v (nil: none read).
func (g GH) write(ctx context.Context, what string, v any, method, endpoint string, fields ...string) error {
	args := append([]string{"api", "--method", method, "repos/" + Repo + "/" + endpoint}, fields...)
	out, err := g.call(ctx, apiLimit, args...)
	g.wrote(what, err)
	if err != nil || v == nil {
		return err
	}
	return decode(args, out, v)
}

func decode(args []string, out []byte, v any) error {
	if err := json.Unmarshal(out, v); err != nil {
		return failure.New(failure.GitHubFailed, map[string]any{"args": args, "error": err.Error()}, "gh %s: the answer is not what GitHub sends: %v", strings.Join(args, " "), err)
	}
	return nil
}

// --- releases ---

// Releases are all the repository's releases, drafts included (the token
// may write contents).
func (g GH) Releases(ctx context.Context) ([]Release, error) {
	var all []Release
	err := g.pages(ctx, "releases?per_page=100", func(dec *json.Decoder) error {
		var page []Release
		if err := dec.Decode(&page); err != nil {
			return err
		}
		all = append(all, page...)
		return nil
	})
	return all, err
}

// Release reads one release by its id.
func (g GH) Release(ctx context.Context, id int64) (Release, error) {
	var r Release
	err := g.get(ctx, &r, "releases/"+strconv.FormatInt(id, 10))
	return r, err
}

// Latest reads the repository's latest release.
func (g GH) Latest(ctx context.Context) (Release, error) {
	var r Release
	err := g.get(ctx, &r, "releases/latest")
	return r, err
}

// AssetBytes is the content of one asset, by its id (a draft's too).
func (g GH) AssetBytes(ctx context.Context, id int64) ([]byte, error) {
	return g.call(ctx, downloadLimit, "api", "--method", "GET", "-H", "Accept: application/octet-stream", "repos/"+Repo+"/releases/assets/"+strconv.FormatInt(id, 10))
}

// Page is what a release shows: its title and notes.
type Page struct{ Title, Notes string }

// CreateDraft creates a draft release for tag on the full commit — no tag
// is made until it is published — not a prerelease.
func (g GH) CreateDraft(ctx context.Context, tag, commit string, p Page) (Release, error) {
	args := []string{"api", "--method", "POST", "repos/" + Repo + "/releases", "-f", "tag_name=" + tag, "-f", "target_commitish=" + commit,
		"-f", "name=" + p.Title, "-f", "body=" + p.Notes, "-F", "draft=true", "-F", "prerelease=false"}
	out, err := g.call(ctx, apiLimit, args...)
	what := "create a draft for " + tag + " on " + commit
	if err != nil {
		g.wrote(what, err)
		return Release{}, err
	}
	var r Release
	err = decode(args, out, &r)
	if err == nil {
		what += fmt.Sprintf(" → release %d", r.ID)
	}
	g.wrote(what, nil)
	return r, err
}

// DeleteRelease deletes one release by its id.
func (g GH) DeleteRelease(ctx context.Context, id int64) error {
	return g.write(ctx, fmt.Sprintf("delete draft %d", id), nil, "DELETE", "releases/"+strconv.FormatInt(id, 10))
}

// Upload uploads files (paths; each asset takes its base name) to the
// release gh finds by tag: the published one, else the draft carrying it.
func (g GH) Upload(ctx context.Context, tag string, paths []string) error {
	_, err := g.call(ctx, uploadLimit, append([]string{"release", "upload", tag, "--repo", Repo, "--"}, paths...)...)
	g.wrote(fmt.Sprintf("upload %d files to the draft of %s", len(paths), tag), err)
	return err
}

// Publish asks GitHub to make the draft id public on tag and the
// repository's latest release; GitHub then makes the tag on the draft's
// target. Its title and notes are not sent: they stay the draft's. The
// reply is not read: whether the call took effect is known only by
// reading the release back (a lost reply looks like a call refused).
func (g GH) Publish(ctx context.Context, id int64, tag string) error {
	return g.write(ctx, fmt.Sprintf("make release %d public on %s, the latest", id, tag), nil, "PATCH", "releases/"+strconv.FormatInt(id, 10),
		"-f", "tag_name="+tag, "-F", "draft=false", "-f", "make_latest=true")
}

// TagCommit is the commit the remote's tag names; "" with found true for a
// tag that names something else than a commit (an annotated tag, which a
// release never makes), found false when there is no such tag.
func (g GH) TagCommit(ctx context.Context, tag string) (commit string, found bool, err error) {
	var ref struct {
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	err = g.get(ctx, &ref, "git/ref/tags/"+url.PathEscape(tag))
	switch {
	case notFound(err):
		return "", false, nil
	case err != nil:
		return "", false, err
	case ref.Object.Type != "commit":
		return "", true, nil
	}
	return ref.Object.SHA, true, nil
}

// --- commits ---

// Comparison is how head stands against base, as GitHub compares them.
type Comparison struct {
	Status string `json:"status"` // head against base: identical, ahead, behind, diverged
	Files  []struct {
		Name     string `json:"filename"`
		Previous string `json:"previous_filename"`
	} `json:"files"`
}

// MaxCompareFiles is how many changed files GitHub lists at most in one
// comparison: more are left out without a word.
const MaxCompareFiles = 300

// Compare compares base with head; found is false when GitHub knows one of
// them not (404).
func (g GH) Compare(ctx context.Context, base, head string) (c Comparison, found bool, err error) {
	err = g.get(ctx, &c, "compare/"+base+"..."+head)
	if notFound(err) {
		return Comparison{}, false, nil
	}
	return c, err == nil, err
}

// --- Actions ---

// Run is one run of a workflow.
type Run struct {
	ID           int64  `json:"id"`
	Path         string `json:"path"`
	DisplayTitle string `json:"display_title"`
	Event        string `json:"event"`
	HeadSHA      string `json:"head_sha"`
	HeadBranch   string `json:"head_branch"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	Attempt      int    `json:"run_attempt"`
}

// Runs are the runs of the workflow file (its name below
// .github/workflows/) on commit, newest first.
func (g GH) Runs(ctx context.Context, file, commit string) ([]Run, error) {
	var all []Run
	err := g.pages(ctx, "actions/workflows/"+url.PathEscape(file)+"/runs?per_page=100&head_sha="+url.QueryEscape(commit), func(dec *json.Decoder) error {
		var page struct {
			Runs []Run `json:"workflow_runs"`
		}
		if err := dec.Decode(&page); err != nil {
			return err
		}
		all = append(all, page.Runs...)
		return nil
	})
	return all, err
}

// TriggeringActor is the login of who triggered attempt n (from 1) of the
// run id.
func (g GH) TriggeringActor(ctx context.Context, id int64, n int) (string, error) {
	var a struct {
		Actor struct {
			Login string `json:"login"`
		} `json:"triggering_actor"`
	}
	err := g.get(ctx, &a, fmt.Sprintf("actions/runs/%d/attempts/%d", id, n))
	return a.Actor.Login, err
}

// Job is one job of a run's attempt.
type Job struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// Jobs are the jobs of the run id's latest attempt.
func (g GH) Jobs(ctx context.Context, id int64) ([]Job, error) {
	var all []Job
	err := g.pages(ctx, fmt.Sprintf("actions/runs/%d/jobs?per_page=100", id), func(dec *json.Decoder) error {
		var page struct {
			Jobs []Job `json:"jobs"`
		}
		if err := dec.Decode(&page); err != nil {
			return err
		}
		all = append(all, page.Jobs...)
		return nil
	})
	return all, err
}

// Artifact is one artifact of a run.
type Artifact struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Expired bool   `json:"expired"`
}

// Artifacts are the run id's artifacts called name.
func (g GH) Artifacts(ctx context.Context, id int64, name string) ([]Artifact, error) {
	var all []Artifact
	err := g.pages(ctx, fmt.Sprintf("actions/runs/%d/artifacts?per_page=100&name=%s", id, url.QueryEscape(name)), func(dec *json.Decoder) error {
		var page struct {
			Artifacts []Artifact `json:"artifacts"`
		}
		if err := dec.Decode(&page); err != nil {
			return err
		}
		all = append(all, page.Artifacts...)
		return nil
	})
	return all, err
}

// Download puts the files of the run id's artifact called name into dir.
func (g GH) Download(ctx context.Context, id int64, name, dir string) error {
	_, err := g.call(ctx, downloadLimit, "run", "download", strconv.FormatInt(id, 10), "--repo", Repo, "--name", name, "--dir", dir)
	return err
}

// String names a release for a report.
func (r Release) String() string {
	state := "public"
	if r.Draft {
		state = "draft"
	}
	return fmt.Sprintf("release %d (%s, %s, target %s)", r.ID, r.Tag, state, r.Target)
}
