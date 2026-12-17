package candidate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
)

// CodeNotRecordable says the checkout holds something a plain run's key
// cannot stand for: an ignored directory git lists whole (a nested
// repository), an ignored entry or a setting file that is not a file or a
// link, or one of the settings of the repository's own configuration that
// refusedSetting names.
const CodeNotRecordable = "not_recordable"

// AsCommitted checks that the checkout of c is the commit, both as git
// sees it and as what lies on disk: the real index holds the commit's tree
// with no entry flagged (skip-worktree, assume-unchanged) or unmerged, and
// the working tree holds exactly that tree and no untracked file that is
// not ignored, whatever the real index hides or status.showUntrackedFiles
// says. For the working tree git compares it against a fresh index read
// from the commit, written into scratch (a directory of the caller's own,
// outside the repository), so the repository itself is only read. It
// returns the fingerprint of the ignored files: each one's path and
// content (a link's target), sorted by path; git lists the files of an
// ignored directory one by one.
func AsCommitted(ctx context.Context, g Git, c Candidate, scratch string) (string, error) {
	if err := indexIsCommit(ctx, g, c); err != nil {
		return "", err
	}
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

// indexIsCommit checks the real index is the commit's tree, every entry
// plain: what a test reading the index (git ls-files) sees is the commit.
func indexIsCommit(ctx context.Context, g Git, c Candidate) error {
	entries, err := g.ask(ctx, c.Top, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	var flagged []string
	for _, e := range strings.Split(string(entries), "\x00") {
		if e != "" && !strings.HasPrefix(e, "H ") {
			flagged = append(flagged, e)
		}
	}
	if len(flagged) > 0 {
		return cli.NewError(CodeDirtyWorktree, "the index of "+c.Top+" holds entries flagged (skip-worktree, assume-unchanged) or unmerged, as git ls-files -v tags them: "+
			firstLines(strings.Join(flagged, "\n"), 5), "", nil)
	}
	staged, err := g.ask(ctx, c.Top, "diff-index", "--cached", "--name-status", "-z", c.Commit, "--")
	if err != nil {
		return err
	}
	if len(staged) > 0 {
		return cli.NewError(CodeDirtyWorktree, "the index of "+c.Top+" is not commit "+c.Commit+" (changes staged, or files taken out of it): "+
			firstLines(strings.ReplaceAll(string(staged), "\x00", " "), 5), "", nil)
	}
	return nil
}

// settingFiles are the files and directories of a git directory that the
// run key fingerprints as the repository's own settings rather than its
// history.
var settingFiles = []string{"config", "config.worktree", "info", "hooks", "objects/info/alternates", "objects/info/http-alternates", "shallow"}

// RepositorySettings fingerprints settingFiles of the checkout's git
// directory and of the common one, each file by path and content (a link
// by its target). It refuses with CodeNotRecordable when the repository's
// own configuration (scopes local and worktree) sets a key refusedSetting
// names, or when an entry below settingFiles is neither a file nor a
// link. What this leaves out is under "What the key leaves out" in
// FORMAT.md of package record.
func RepositorySettings(ctx context.Context, g Git, c Candidate) (string, error) {
	names, err := g.ask(ctx, c.Top, "config", "--list", "--show-scope", "--name-only")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(names), "\n") {
		scope, key, ok := strings.Cut(line, "\t")
		if ok && (scope == "local" || scope == "worktree") && refusedSetting(strings.ToLower(key)) {
			return "", cli.NewError(CodeNotRecordable, fmt.Sprintf("the repository's own configuration sets %s, whatever its value one of the settings a run record is refused for (tools/mingos-test/internal/record/FORMAT.md, \"When a run looks its record up, and when it writes one\")", key), "", nil)
		}
	}
	gitDir, err := g.ask(ctx, c.Top, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	dirs := map[string]string{"git-dir": strings.TrimSpace(string(gitDir))}
	if c.CommonDir != dirs["git-dir"] {
		dirs["common-dir"] = c.CommonDir
	}
	h := sha256.New()
	for _, label := range []string{"git-dir", "common-dir"} {
		dir, ok := dirs[label]
		if !ok {
			continue
		}
		for _, name := range settingFiles {
			if err := settingSums(h, dir, label, name); err != nil {
				return "", err
			}
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// refusedSetting says a configuration key, lower-cased, is one of the
// seven whose setting, whatever its value, stops a run record; why each is
// on the list, and that other keys naming a file are not, is under "When a
// run looks its record up, and when it writes one" in FORMAT.md of
// package record.
func refusedSetting(key string) bool {
	switch key {
	case "core.attributesfile", "core.excludesfile", "core.hookspath", "core.worktree", "core.fsmonitor", "include.path":
		return true
	}
	return strings.HasPrefix(key, "includeif.") && strings.HasSuffix(key, ".path")
}

// settingSums writes into h each file at or below dir/name, in walk order
// (sorted), by its path under label and its content; a name that is not
// there is left out.
func settingSums(h io.Writer, dir, label, name string) error {
	root := filepath.Join(dir, filepath.FromSlash(name))
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sum, err := entrySum(dir, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s/%s\x00%s\n", label, filepath.ToSlash(rel), sum)
		return nil
	})
}

// entrySum fingerprints one entry below top: a file by its content, a link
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
	case fi.IsDir():
		return "", cli.NewError(CodeNotRecordable, fmt.Sprintf("%s in %s is a directory git does not look into (a repository of its own): what it holds cannot be fingerprinted", rel, top), "", nil)
	case !fi.Mode().IsRegular():
		return "", cli.NewError(CodeNotRecordable, fmt.Sprintf("%s in %s is not a file or a link (mode %v): what it holds cannot be fingerprinted", rel, top, fi.Mode().Type()), "", nil)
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
