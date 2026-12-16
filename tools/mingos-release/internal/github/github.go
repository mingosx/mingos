// Package github is what the release tool asks of GitHub, through gh: the
// token's account, the releases of a tag, and the writes of a publish —
// create a draft, change it, delete an asset, upload, make it public.
// Every call names the repository; gh takes the token from GH_TOKEN in its
// environment, never from an argument.
package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
)

// Repo is the repository releases are published in.
const Repo = "mingosx/mingos"

// MachineLogin is the studio's machine account: the only account a release
// is published as. It is the identity the public release page shows anyway.
const MachineLogin = "mupenzibosco-glitch"

// The bounds: one API call; one upload of every file of a release.
const (
	apiLimit    = 2 * time.Minute
	uploadLimit = 30 * time.Minute
)

// GH is gh bound to its environment.
type GH struct {
	Path string   // the gh binary
	Env  []string // its environment, GH_TOKEN in it
	Dir  string   // its working directory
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
		return nil, failure.New(failure.GitHubFailed, details, "gh %s exited %d: %s", strings.Join(args, " "), r.Exit, line)
	}
	return r.Stdout, nil
}

// api calls the REST API on an endpoint of the repository ("" for the
// repository itself) and decodes the answer into v (nil: none expected).
func (g GH) api(ctx context.Context, v any, method, endpoint string, fields ...string) error {
	args := append([]string{"api", "--method", method, "repos/" + Repo + endpoint}, fields...)
	out, err := g.call(ctx, apiLimit, args...)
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

// Account is the login of the account the environment's token belongs to.
func (g GH) Account(ctx context.Context) (string, error) {
	args := []string{"api", "user"}
	out, err := g.call(ctx, apiLimit, args...)
	if err != nil {
		return "", err
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := decode(args, out, &u); err != nil {
		return "", err
	}
	return u.Login, nil
}

// Releases are the repository's releases carrying tag, drafts included,
// oldest first.
func (g GH) Releases(ctx context.Context, tag string) ([]Release, error) {
	args := []string{"api", "--method", "GET", "--paginate", "repos/" + Repo + "/releases?per_page=100"}
	out, err := g.call(ctx, apiLimit, args...)
	if err != nil {
		return nil, err
	}
	// --paginate prints each page as a JSON array of its own.
	var all []Release
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var page []Release
		if err := dec.Decode(&page); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, failure.New(failure.GitHubFailed, map[string]any{"args": args, "error": err.Error()},
				"gh %s: the answer is not a list of releases: %v", strings.Join(args, " "), err)
		}
		all = append(all, page...)
	}
	all = slices.DeleteFunc(all, func(r Release) bool { return r.Tag != tag })
	slices.SortFunc(all, func(a, b Release) int { return cmp.Compare(a.ID, b.ID) })
	return all, nil
}

// Get reads one release by its id.
func (g GH) Get(ctx context.Context, id int64) (Release, error) {
	var r Release
	err := g.api(ctx, &r, "GET", "/releases/"+strconv.FormatInt(id, 10))
	return r, err
}

// Page is what a release shows: its title and notes, and the commit its
// tag is made on when it is published.
type Page struct{ Title, Notes, Target string }

// CreateDraft creates a draft release for tag (no tag is made until it is
// published), not a prerelease.
func (g GH) CreateDraft(ctx context.Context, tag string, p Page) (Release, error) {
	var r Release
	err := g.api(ctx, &r, "POST", "/releases", "-f", "tag_name="+tag, "-f", "target_commitish="+p.Target,
		"-f", "name="+p.Title, "-f", "body="+p.Notes, "-F", "draft=true", "-F", "prerelease=false")
	return r, err
}

// UpdateDraft sets a draft's page. Like every update it names the tag:
// GitHub takes a draft off its tag when an update does not name it (gh's
// own release edit always sends it, cli/cli#5422).
func (g GH) UpdateDraft(ctx context.Context, id int64, tag string, p Page) error {
	return g.api(ctx, nil, "PATCH", "/releases/"+strconv.FormatInt(id, 10), "-f", "tag_name="+tag, "-f", "target_commitish="+p.Target,
		"-f", "name="+p.Title, "-f", "body="+p.Notes, "-F", "prerelease=false")
}

// DeleteAsset deletes one asset by its id.
func (g GH) DeleteAsset(ctx context.Context, id int64) error {
	return g.api(ctx, nil, "DELETE", "/releases/assets/"+strconv.FormatInt(id, 10))
}

// Upload uploads files (paths; each asset takes its base name) to the
// release gh finds by tag: the published one, else the draft carrying it.
func (g GH) Upload(ctx context.Context, tag string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	_, err := g.call(ctx, uploadLimit, append([]string{"release", "upload", tag, "--repo", Repo, "--"}, paths...)...)
	return err
}

// Publish asks GitHub to make a draft public, on tag, and the repository's
// latest release; GitHub then makes the tag on the draft's target if it is
// not there yet. Its reply is not read: whether the call took effect is
// known only by reading the release back (a lost reply looks like a call
// refused).
func (g GH) Publish(ctx context.Context, id int64, tag string) error {
	return g.api(ctx, nil, "PATCH", "/releases/"+strconv.FormatInt(id, 10), "-f", "tag_name="+tag, "-F", "draft=false", "-f", "make_latest=true")
}

// String names a release for a report.
func (r Release) String() string {
	state := "public"
	if r.Draft {
		state = "draft"
	}
	return fmt.Sprintf("release %d (%s, %s, target %s)", r.ID, r.Tag, state, r.Target)
}
