// Package candidate is the commit a verdict judges: it resolves the name
// the caller gave in the repository and takes the commit's content out into
// a copy with a git repository of its own.
//
// The original repository is only read: every git command run in it is
// read-only and passes --no-optional-locks, so its index is not refreshed.
// The copy's repository is made from nothing (init, add, commit): no
// setting, alternate object store or remote of it names the original, and
// every git command run for the copy names its directories explicitly
// (GIT_DIR, GIT_WORK_TREE) with the caller's own git configuration left
// out, so git can never find its way from the copy to anything else.
package candidate

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
)

// Error codes.
const (
	CodeNotInRepository = "not_in_repository"
	CodeCommitNotFound  = "commit_not_found"
	CodeNoModule        = "no_module_in_commit"
	CodeNotAtCandidate  = "not_at_candidate"
	CodeDirtyWorktree   = "dirty_worktree"
	CodeCopyInside      = "copy_inside_repository"
	CodeCopyFailed      = "copy_failed"
	CodeCopyTimedOut    = "copy_timed_out"
)

// askLimit bounds a quick git question.
const askLimit = 30 * time.Second

// pipeGrace is how long a git command of Copy that was ended at Copy's limit
// may keep its pipes open — through a child of its own that outlives it —
// before exec closes them (Cmd.WaitDelay). What that bounds: on macOS, with
// a child holding git's stdout and stderr, Copy returned at its limit plus
// this (measured). Not bounded: a child holding stdout once every holder of
// git's stderr has closed it — Go 1.27.4's os/exec then closes no pipe
// (watchCtx) and the read waits for the child. On Windows it was not run:
// there Go 1.27.4's Close of a pipe calls CancelIoEx and then waits for the
// pending read (internal/poll/fd_windows.go), and whether that ends the
// read is not known, so no bound is claimed there.
const pipeGrace = 5 * time.Second

// errCopyLimit is the cause of Copy's context ending at Copy's own limit,
// told apart from the caller's context ending.
var errCopyLimit = errors.New("the copy's time limit")

// Git is the git binary and the caller's environment.
type Git struct {
	Path string
	Env  []string
}

// Candidate is a resolved commit and where it was asked from.
type Candidate struct {
	Commit    string // full commit id
	Tree      string // its tree object id
	Top       string // the top of the working tree the verdict was asked in
	CommonDir string // the repository's git directory, shared by its worktrees
	Prefix    string // the caller's directory relative to Top, slash-separated, "" at the top
	Module    string // the directory of the module the caller is in, in the commit's tree: slash-separated, "" at the top
}

// Resolve names the commit, the way git takes a name: a full or short id,
// a branch, a tag (an annotated tag is peeled to its commit). dir is the
// caller's directory.
func Resolve(ctx context.Context, g Git, dir, name string) (Candidate, error) {
	out, err := g.ask(ctx, dir, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-common-dir", "--show-prefix")
	if err != nil {
		return Candidate{}, cli.NewError(CodeNotInRepository, dir+" is not inside a git working tree: "+err.Error(),
			"run it inside the repository whose commit you want judged", nil)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 3 {
		return Candidate{}, fmt.Errorf("git rev-parse gave %q, not three lines", out)
	}
	c := Candidate{Top: lines[0], CommonDir: lines[1], Prefix: strings.TrimSuffix(lines[2], "/")}
	commit, err := g.ask(ctx, dir, "rev-parse", "--verify", "--end-of-options", name+"^{commit}")
	if err != nil {
		return Candidate{}, cli.NewError(CodeCommitNotFound, fmt.Sprintf("git knows no commit %q here: %v", name, err),
			"name a commit of this repository: a commit id, a branch or a tag", nil)
	}
	c.Commit = strings.TrimSpace(string(commit))
	tree, err := g.ask(ctx, dir, "rev-parse", "--verify", "--end-of-options", c.Commit+"^{tree}")
	if err != nil {
		return Candidate{}, err
	}
	c.Tree = strings.TrimSpace(string(tree))
	if c.Module, err = module(ctx, g, dir, c); err != nil {
		return Candidate{}, err
	}
	return c, nil
}

// module finds, in the commit's tree, the go.mod nearest above the
// caller's directory — the module go would run there.
func module(ctx context.Context, g Git, dir string, c Candidate) (string, error) {
	var dirs, files []string
	for d := c.Prefix; ; d = path.Dir(d) {
		if d == "." || d == "/" {
			d = ""
		}
		dirs = append(dirs, d)
		files = append(files, path.Join(d, "go.mod"))
		if d == "" {
			break
		}
	}
	out, err := g.ask(ctx, dir, append([]string{"--literal-pathspecs", "ls-tree", "--full-tree", "--name-only", c.Commit, "--"}, files...)...)
	if err != nil {
		return "", err
	}
	listed := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i, f := range files { // nearest first
		if slices.Contains(listed, f) {
			return dirs[i], nil
		}
	}
	return "", cli.NewError(CodeNoModule, fmt.Sprintf("commit %s holds no go.mod in %q or above it", c.Commit, c.Prefix),
		"run it inside the module whose tests you want judged", nil)
}

// AtCandidate checks the working tree the verdict was asked in is a clean
// checkout of the candidate: its HEAD is the commit, and git status shows
// nothing — no change to a tracked file, staged or not, no untracked file
// (ignored files do not count). The entry that judges is built from this
// checkout, so only then are its rules the candidate's.
func AtCandidate(ctx context.Context, g Git, c Candidate) error {
	head, err := g.ask(ctx, c.Top, "rev-parse", "--verify", "HEAD")
	at := strings.TrimSpace(string(head))
	if err != nil {
		at = "no commit git can name (" + err.Error() + ")"
	}
	if at != c.Commit {
		return cli.NewError(CodeNotAtCandidate, fmt.Sprintf("the checkout %s is at %s, not at the commit named, %s", c.Top, at, c.Commit),
			"judge a commit in a clean checkout of it: check it out there first, or run the verdict in a worktree at that commit", nil)
	}
	status, err := g.ask(ctx, c.Top, "status", "--porcelain")
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(status)) > 0 {
		return cli.NewError(CodeDirtyWorktree, "the checkout "+c.Top+" has changes git status shows; the entry judging would be built from them: "+
			firstLines(string(status), 5), "commit or remove the changes, then judge the commit", nil)
	}
	return nil
}

// SameAsCommit checks that each file, an absolute path in the checkout,
// is in the candidate's tree with the same content, byte for byte — the
// check that holds whatever git status shows or hides (an ignored or
// excluded file, untracked files not shown, a skip-worktree or
// assume-unchanged entry). A file missing from the tree or differing from
// it is a dirty checkout.
func SameAsCommit(ctx context.Context, g Git, c Candidate, files []string) error {
	if len(files) == 0 {
		return nil
	}
	rels := make([]string, len(files))
	for i, f := range files {
		dir, err := filepath.EvalSymlinks(filepath.Dir(f)) // the checkout's top is a real path
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(c.Top, filepath.Join(dir, filepath.Base(f)))
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("%s, a file this program is built from, is not inside the checkout %s", f, c.Top)
		}
		rels[i] = filepath.ToSlash(rel)
	}
	listed, err := g.ask(ctx, c.Top, append([]string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", c.Commit, "--"}, rels...)...)
	if err != nil {
		return err
	}
	inTree := map[string]string{} // path → blob id
	for _, entry := range strings.Split(strings.TrimSuffix(string(listed), "\x00"), "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		if fields := strings.Fields(meta); ok && len(fields) == 3 && fields[1] == "blob" {
			inTree[p] = fields[2]
		}
	}
	hashed, err := g.askWithInput(ctx, c.Top, strings.Join(files, "\n")+"\n", "hash-object", "--no-filters", "--stdin-paths")
	if err != nil {
		return err
	}
	ids := strings.Fields(string(hashed))
	var differ []string
	for i, rel := range rels {
		if i >= len(ids) || inTree[rel] != ids[i] {
			differ = append(differ, rel)
		}
	}
	if len(differ) > 0 {
		return cli.NewError(CodeDirtyWorktree, fmt.Sprintf("the checkout %s holds files this program is built from that are not the commit's, "+
			"whatever git status shows (ignored, untracked, or hidden by an index flag): %s", c.Top, firstLines(strings.Join(differ, "\n"), 5)),
			"remove or commit them, rebuild by running go tool mingos-test again, then judge the commit", differ)
	}
	return nil
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "; ")
}

// ask runs a read-only git command in dir.
func (g Git) ask(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return g.askWithInput(ctx, dir, "", args...)
}

// askWithInput is ask with input on the command's stdin.
func (g Git) askWithInput(ctx context.Context, dir, input string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, g.Path, append([]string{"--no-optional-locks"}, args...)...)
	cmd.Dir, cmd.Env = dir, g.Env
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Copy takes the candidate's content out into dst, a directory that must
// not exist yet and must lie outside the repository, and makes dst a git
// repository of its own whose one commit holds that content. It then
// checks the copy's tree is the candidate's tree: what git archive left out
// or changed (export-ignore, export-subst, a submodule) cannot pass.
//
// limit bounds all of it. Reaching it ends the git command then running and
// fails with CodeCopyTimedOut, naming the limit; ctx ending first is the
// caller's doing, not the limit, and fails like any other failure, with
// CodeCopyFailed.
func Copy(ctx context.Context, g Git, c Candidate, dst string, limit time.Duration) error {
	if err := outside(dst, c.Top, c.CommonDir); err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return cli.NewError(CodeCopyFailed, err.Error(), "", nil)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, errCopyLimit)
	defer cancel()
	step := "taking " + c.Commit + " out of the repository"
	err := extract(ctx, g, c, dst)
	if err == nil {
		step = "making the copy's repository"
		err = initRepository(ctx, g, c, dst)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(context.Cause(ctx), errCopyLimit):
		return cli.NewError(CodeCopyTimedOut, fmt.Sprintf("%s did not end within the copy's time limit, %v, and was stopped there: %v", step, limit, err), "", nil)
	}
	return cli.NewError(CodeCopyFailed, step+": "+err.Error(), "", nil)
}

// copyCommand is a git command of Copy, run in dir with env: ctx ending
// kills it, and pipeGrace later exec closes the pipes a child of it still
// holds, as far as pipeGrace says.
func copyCommand(ctx context.Context, git, dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, pipeGrace
	return cmd
}

// outside refuses a copy inside the working tree or the git directory the
// verdict was asked from.
func outside(dst string, roots ...string) error {
	real, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return cli.NewError(CodeCopyFailed, err.Error(), "", nil)
	}
	for _, root := range roots {
		r, err := filepath.EvalSymlinks(root)
		if err != nil {
			return cli.NewError(CodeCopyFailed, err.Error(), "", nil)
		}
		if rel, err := filepath.Rel(r, real); err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return cli.NewError(CodeCopyInside, fmt.Sprintf("the copy would lie in %s, inside %s", real, r),
				"point TMPDIR at a directory outside the repository", nil)
		}
	}
	return nil
}

// extract streams git archive of the commit into dst. git's output goes on
// past the end-of-archive marker — zeros padding it to a whole record
// (docs/go-stack.md) — so extract reads it to its end, not to the marker,
// and only then waits for git: a git that cannot write all of it never
// exits.
func extract(ctx context.Context, g Git, c Candidate, dst string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := copyCommand(ctx, g.Path, c.Top, g.Env, "--no-optional-locks", "archive", "--format=tar", c.Commit)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	untarErr := untar(tar.NewReader(stdout), dst)
	if untarErr != nil {
		cancel() // stop git; what it still writes goes nowhere
	}
	_, readErr := io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	switch {
	case untarErr != nil:
		return untarErr
	case waitErr != nil:
		return fmt.Errorf("git archive: %v: %s", waitErr, strings.TrimSpace(stderr.String()))
	}
	return readErr
}

// untar writes every entry of r below dst: directories, files (executable
// or not, the one mode git keeps) and symbolic links. A path that leaves
// dst or names a .git is refused: a copy holds no repository but its own.
func untar(r *tar.Reader, dst string) error {
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue // the commit id git puts first
		}
		rel := filepath.FromSlash(strings.TrimSuffix(h.Name, "/"))
		if !filepath.IsLocal(rel) || namesGit(rel) {
			return fmt.Errorf("archive entry %q is not a path inside the copy", h.Name)
		}
		p := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := place(r, h, p); err != nil {
			return err
		}
	}
}

func place(r io.Reader, h *tar.Header, p string) error {
	switch h.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(p, 0o755)
	case tar.TypeSymlink:
		return os.Symlink(h.Linkname, p)
	case tar.TypeReg:
		mode := fs.FileMode(0o644)
		if h.Mode&0o111 != 0 {
			mode = 0o755
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, r)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	return fmt.Errorf("archive entry %q of type %q", h.Name, h.Typeflag)
}

// namesGit reports whether a path element is .git, in any case (a
// case-insensitive file system takes .GIT for it).
func namesGit(rel string) bool {
	for _, el := range strings.Split(rel, string(filepath.Separator)) {
		if strings.EqualFold(el, ".git") {
			return true
		}
	}
	return false
}

// initRepository makes dst a repository whose one commit holds what is in
// dst, and checks that commit's tree is the candidate's.
func initRepository(ctx context.Context, g Git, c Candidate, dst string) error {
	if _, err := os.Lstat(filepath.Join(dst, ".git")); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s already holds a .git (%v)", dst, err)
	}
	env := CopyEnv(g.Env, dst)
	run := func(args ...string) (string, error) {
		cmd := copyCommand(ctx, g.Path, dst, env, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(string(out)), nil
	}
	steps := [][]string{
		{"init", "-q"},
		{"add", "--all", "--force"},
		{"commit", "-q", "--no-verify", "--allow-empty", "-m", "copy of " + c.Commit + " for a verdict"},
	}
	for _, s := range steps {
		if _, err := run(s...); err != nil {
			return err
		}
	}
	tree, err := run("rev-parse", "--verify", "HEAD^{tree}")
	if err != nil {
		return err
	}
	if tree != c.Tree {
		return fmt.Errorf("the copy's tree %s is not the commit's tree %s: git archive left out or changed part of it — "+
			"an export-ignore or export-subst attribute, a submodule, or a smudge filter of the caller's git configuration "+
			"that an attribute of the commit selects (git-lfs installs such a filter)", tree, c.Tree)
	}
	return nil
}

// CopyEnv is the environment of every git command run for the copy in dir:
// the caller's without any GIT_ variable, then the copy's directories named
// explicitly, no system or user configuration, and a fixed identity for
// its one commit.
func CopyEnv(env []string, dir string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=mingos-test", "GIT_AUTHOR_EMAIL=mingos-test@verdict.invalid",
		"GIT_COMMITTER_NAME=mingos-test", "GIT_COMMITTER_EMAIL=mingos-test@verdict.invalid")
}
