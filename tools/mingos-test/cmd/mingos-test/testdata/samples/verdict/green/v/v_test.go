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

// TestCopyIsNotTheOriginalRepository fails when the tests run inside the
// repository the verdict was taken from, or where git leads back to it: a
// verdict runs in a copy of the commit with nothing that points git at the
// original. originRepo (the original's real path) comes from a file the
// outer test generates and commits.
func TestCopyIsNotTheOriginalRepository(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if within(dir, originRepo) {
		t.Fatalf("the tests run in %s, inside the original repository %s", dir, originRepo)
	}
	if !gitAbove(t, dir) {
		return
	}
	for _, args := range [][]string{{"rev-parse", "--absolute-git-dir"}, {"rev-parse", "--path-format=absolute", "--git-common-dir"}} {
		out := git(t, dir, args...)
		got := strings.TrimSpace(out)
		if real, err := filepath.EvalSymlinks(got); err == nil {
			got = real
		}
		if within(got, originRepo) {
			t.Fatalf("git %v in %s gives %s, inside the original repository %s", args, dir, got, originRepo)
		}
		if args[1] != "--absolute-git-dir" {
			alt, err := os.ReadFile(filepath.Join(got, "objects", "info", "alternates"))
			if err == nil && strings.Contains(string(alt), originRepo) {
				t.Fatalf("%s borrows objects from the original repository: %s", filepath.Join(got, "objects", "info", "alternates"), alt)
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
