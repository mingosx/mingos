package v

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// TestValue is tier 1.
func TestValue(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestValueAgain is tier 2.
//
//mingos:tier 2
func TestValueAgain(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestDeep is tier 3: a verdict runs every tier.
//
//mingos:tier 3
func TestDeep(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestCopyIsNotTheOriginalRepository fails when the tests run inside, or
// where git leads back to, a repository the verdict was taken from: a
// verdict runs in a copy of the commit with nothing that points git at the
// original. originRepos (from a file the outer test generates and commits)
// lists, one per line, each such directory — the sample's repository and,
// when the verdict is given from a linked worktree, that worktree too —
// each as the outer test was given it and as its real path.
//
// This is a judgement on results, not on how the copy is made: the copy's
// directory is outside every original, and nothing git in the copy reports
// — its configuration with where each setting comes from (a clone keeps
// the original as its remote there), its git directory and common
// directory, the object stores it borrows from — names an original. How
// the copy is made beyond that is for code review to read in the source.
func TestCopyIsNotTheOriginalRepository(t *testing.T) {
	var origins []string
	for _, o := range strings.Split(originRepos, "\n") {
		if o != "" {
			origins = append(origins, o)
		}
	}
	if len(origins) == 0 {
		t.Fatal("originRepos lists no directory")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	here := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		here = append(here, real)
	}
	for _, h := range here {
		for _, o := range origins {
			if within(h, o) {
				t.Fatalf("the tests run in %s, inside the original %s", h, o)
			}
		}
	}
	if !gitAbove(t, dir) {
		return
	}
	reports := map[string]string{
		"git config --list --show-origin":  git(t, dir, "config", "--list", "--show-origin"),
		"git rev-parse --absolute-git-dir": git(t, dir, "rev-parse", "--absolute-git-dir"),
	}
	common := git(t, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	reports["git rev-parse --git-common-dir"] = common
	if alt, err := os.ReadFile(filepath.Join(common, "objects", "info", "alternates")); err == nil {
		reports["objects/info/alternates"] = string(alt)
	}
	for _, p := range []string{reports["git rev-parse --absolute-git-dir"], common} {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			reports["the real path of "+p] = real
		}
	}
	for what, out := range reports {
		for _, o := range origins {
			if strings.Contains(out, o) {
				t.Errorf("%s in the copy names the original %s:\n%s", what, o, out)
			}
		}
	}
}

// TestModuleRootListsItsCommittedFiles runs git at the module root, as a
// real test of the repository does (it lists the tracked files): in the
// copy a verdict runs in, git must work and know the committed files.
func TestModuleRootListsItsCommittedFiles(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the package directory")
		}
		dir = parent
	}
	files := strings.Split(git(t, dir, "ls-files"), "\n")
	for _, want := range []string{"v/v.go", "v/v_test.go"} {
		if !slices.Contains(files, want) {
			t.Errorf("git ls-files at the module root %s lists %q; want it to hold %s", dir, files, want)
		}
	}
}

// within reports whether p is root or below it.
func within(p, root string) bool {
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}

// gitAbove reports whether a .git (file or directory) is in dir or above.
func gitAbove(t *testing.T, dir string) bool {
	for {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		switch {
		case err == nil:
			return true
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			t.Fatalf("looking for %s: %v", filepath.Join(dir, ".git"), err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// git runs git from PATH in dir, with no user or system configuration.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}
