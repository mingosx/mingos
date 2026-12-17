package candidate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
)

// CodeNotRecordable says the working tree holds something a plain run's
// key cannot stand for: an ignored directory git lists whole (a nested
// repository) or an ignored entry that is not a file or a link.
const CodeNotRecordable = "not_recordable"

// AsCommitted checks that the working tree of c holds exactly the
// commit's tree, whatever the real index says or hides — staged changes,
// skip-worktree and assume-unchanged entries, status.showUntrackedFiles —
// and no untracked file that is not ignored. git compares the working tree
// against a fresh index read from the commit, written into scratch (a
// directory of the caller's own, outside the repository), so the
// repository itself is only read. It returns the fingerprint of the
// ignored files: each one's path and content (a link's target), sorted by
// path; git lists the files of an ignored directory one by one.
func AsCommitted(ctx context.Context, g Git, c Candidate, scratch string) (string, error) {
	fresh := Git{Path: g.Path, Env: append(slices.Clone(g.Env), "GIT_INDEX_FILE="+filepath.Join(scratch, "index"))}
	if _, err := fresh.ask(ctx, c.Top, "read-tree", c.Commit); err != nil {
		return "", err
	}
	status, err := fresh.ask(ctx, c.Top, "-c", "core.fsmonitor=false", "status", "--porcelain", "-z",
		"--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return "", err
	}
	if len(status) > 0 {
		return "", cli.NewError(CodeDirtyWorktree, "the working tree "+c.Top+" is not commit "+c.Commit+
			" (git status against the commit, index flags and status settings left out): "+firstLines(strings.ReplaceAll(string(status), "\x00", "\n"), 5), "", nil)
	}
	listed, err := fresh.ask(ctx, c.Top, "ls-files", "-z", "--others", "--ignored", "--exclude-standard")
	if err != nil {
		return "", err
	}
	var paths []string
	for _, p := range strings.Split(string(listed), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	h := sha256.New()
	for _, p := range paths {
		sum, err := entrySum(c.Top, p)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%s\n", p, sum)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// entrySum fingerprints one ignored entry: a file by its content, a link
// by its target. Anything else cannot be told apart from a changed one.
func entrySum(top, rel string) (string, error) {
	p := filepath.Join(top, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
	fi, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(p)
		return "link:" + target, err
	case !fi.Mode().IsRegular():
		return "", cli.NewError(CodeNotRecordable, fmt.Sprintf("the ignored entry %s is a %v, not a file or a link: what it holds cannot be fingerprinted", rel, fi.Mode().Type()), "", nil)
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
