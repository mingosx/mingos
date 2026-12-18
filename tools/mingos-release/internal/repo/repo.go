// Package repo is what the release tool asks git: about the main checkout
// (the repository of the working directory) — read only — and the clean
// clone a release is built in.
package repo

import (
	"bytes"
	"context"
	"strings"
	"time"

	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
)

// The bounds of the git calls: local ones read a few objects; a clone
// copies the repository's objects.
const (
	localLimit = 2 * time.Minute
	cloneLimit = 10 * time.Minute
)

// Git is git bound to the main checkout.
type Git struct {
	Path string   // the git binary
	Env  []string // its environment in the main checkout
	Dir  string   // the working directory: inside the main checkout
}

// run runs git with args in dir and returns its stdout, or the error
// object for a git that failed.
func (g Git) run(ctx context.Context, env []string, dir string, limit time.Duration, args ...string) (string, int, error) {
	r, err := proc.Run(ctx, proc.Cmd{Path: g.Path, Args: args, Env: env, Dir: dir, Limit: limit})
	if err != nil {
		return "", 0, failure.New(failure.GitFailed, map[string]any{"args": args, "error": err.Error()}, "git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(r.Stdout)), r.Exit, gitFailed(args, r)
}

func gitFailed(args []string, r proc.Result) error {
	if r.Exit == 0 {
		return nil
	}
	return failure.New(failure.GitFailed, map[string]any{"args": args, "exit": r.Exit, "stderr": strings.TrimSpace(string(r.Stderr))},
		"git %s exited %d: %s", strings.Join(args, " "), r.Exit, firstLine(r.Stderr))
}

func firstLine(b []byte) string {
	line, _, _ := bytes.Cut(bytes.TrimSpace(b), []byte{'\n'})
	return string(line)
}

// CommonDir is the main checkout's repository: the directory a clone is
// taken from (in a linked worktree, the main repository's .git).
func (g Git) CommonDir(ctx context.Context) (string, error) {
	out, _, err := g.run(ctx, g.Env, g.Dir, localLimit, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return out, err
}

// Resolve is the full id of the commit name names in the main checkout: a
// full or short id, a branch or a tag. A name the repository does not hold
// is unknown_commit.
func (g Git) Resolve(ctx context.Context, name string) (string, error) {
	args := []string{"rev-parse", "--verify", "--quiet", "--end-of-options", name + "^{commit}"}
	out, exit, err := g.run(ctx, g.Env, g.Dir, localLimit, args...)
	if exit == 1 { // --quiet: the name names no commit
		return "", failure.New(failure.UnknownCommit, map[string]string{"commit": name}, "the main checkout holds no commit named %q", name)
	}
	return out, err
}

// Clone makes a clean clone of the main checkout's repository at dest,
// its head detached at commit: nothing of the main checkout's working
// tree or index comes along. env is the environment of git in the clone.
func (g Git) Clone(ctx context.Context, env []string, dest, commit string) error {
	common, err := g.CommonDir(ctx)
	if err != nil {
		return err
	}
	if _, _, err := g.run(ctx, env, g.Dir, cloneLimit, "clone", "--quiet", "--no-checkout", "--", common, dest); err != nil {
		return err
	}
	_, _, err = g.run(ctx, env, dest, localLimit, "checkout", "--quiet", "--detach", commit)
	return err
}
