package candidate_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/candidate"
)

// candidateRepo makes a throw-away repository with one committed file and
// returns its top (real path), the file's path and the git to use. Setting
// up runs git as a tool; the checks under test run the real git as their
// referee (test standard 1.4).
func candidateRepo(t *testing.T) (string, string, candidate.Git) {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("git is not on PATH: %v", err)
	}
	g := candidate.Git{Path: gitPath, Env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=sample", "GIT_AUTHOR_EMAIL=sample@sample.invalid",
		"GIT_COMMITTER_NAME=sample", "GIT_COMMITTER_EMAIL=sample@sample.invalid",
	}}
	file := filepath.Join(top, "a.go")
	if err := os.WriteFile(file, []byte("package a\n\nconst Limit = 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "go.mod"), []byte("module sample.invalid/a\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	candidateGit(t, g, top, "init", "-q")
	candidateGit(t, g, top, "add", "a.go", "go.mod")
	candidateGit(t, g, top, "commit", "-q", "-m", "sample")
	return top, file, g
}

func candidateGit(t *testing.T, g candidate.Git, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(g.Path, append([]string{"-C", dir, "-c", "gc.auto=0"}, args...)...)
	cmd.Env = g.Env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// Code review r2 中-1 and r3 拿不准 1 (the check the verdict's clean-checkout
// rule rests on, with no witness: disabling it left every test green).
// Intent [裁]「判决要在候选提交的干净检出里跑……入口能机械判出不符的，就由入口报出」.
// Oracle: git itself — `git status --porcelain` shows nothing in each row
// (checked, and AtCandidate, which reads it, passes), yet the file the
// entry would be built from is not the commit's; SameAsCommit says so with
// dirty_worktree naming the file. Control in the same test: the same
// files unchanged pass. Rows are the three forms review found git status
// blind to: an extra file excluded by .git/info/exclude, the caller's git
// hiding untracked files, and a tracked file changed behind skip-worktree
// (assume-unchanged likewise).
//
//mingos:tier 2
func TestSameAsCommitSeesWhatGitStatusHides(t *testing.T) {
	ctx := context.Background()
	t.Run("the committed files unchanged pass", func(t *testing.T) {
		top, file, g := candidateRepo(t)
		c, err := candidate.Resolve(ctx, g, top, "HEAD")
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if err := candidate.SameAsCommit(ctx, g, c, []string{file, filepath.Join(top, "go.mod")}); err != nil {
			t.Errorf("unchanged committed files: %v; want nil", err)
		}
	})
	rows := []struct {
		name  string
		setup func(t *testing.T, top, file string, g *candidate.Git) []string // returns the files to check
	}{
		{"an extra file excluded by .git/info/exclude", func(t *testing.T, top, file string, g *candidate.Git) []string {
			extra := filepath.Join(top, "zz_local.go")
			if err := os.WriteFile(extra, []byte("package a\n\nfunc init() {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(top, ".git", "info", "exclude"), []byte("zz_local.go\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{file, extra}
		}},
		{"an extra file while git hides untracked files", func(t *testing.T, top, file string, g *candidate.Git) []string {
			extra := filepath.Join(top, "zz_local.go")
			if err := os.WriteFile(extra, []byte("package a\n\nfunc init() {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			g.Env = append(g.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=status.showUntrackedFiles", "GIT_CONFIG_VALUE_0=no")
			return []string{file, extra}
		}},
		{"a tracked file changed behind skip-worktree", func(t *testing.T, top, file string, g *candidate.Git) []string {
			candidateGit(t, *g, top, "update-index", "--skip-worktree", "a.go")
			if err := os.WriteFile(file, []byte("package a\n\nconst Limit = 3600\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{file}
		}},
		{"a tracked file changed behind assume-unchanged", func(t *testing.T, top, file string, g *candidate.Git) []string {
			candidateGit(t, *g, top, "update-index", "--assume-unchanged", "a.go")
			if err := os.WriteFile(file, []byte("package a\n\nconst Limit = 3600\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{file}
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			top, file, g := candidateRepo(t)
			files := r.setup(t, top, file, &g)
			if st := candidateGit(t, g, top, "status", "--porcelain"); strings.TrimSpace(st) != "" {
				t.Fatalf("precondition: git status shows %q; this row needs a checkout git calls clean", st)
			}
			c, err := candidate.Resolve(ctx, g, top, "HEAD")
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if err := candidate.AtCandidate(ctx, g, c); err != nil {
				t.Fatalf("precondition: AtCandidate, which goes by git status, refused: %v", err)
			}
			err = candidate.SameAsCommit(ctx, g, c, files)
			var e *cli.Error
			if !errors.As(err, &e) || e.Code != candidate.CodeDirtyWorktree {
				t.Fatalf("SameAsCommit: %v; want an error with code %s", err, candidate.CodeDirtyWorktree)
			}
			changed := files[len(files)-1]
			if !strings.Contains(e.Message, filepath.Base(changed)) {
				t.Errorf("error %q does not name %s, the file that is not the commit's", e.Message, filepath.Base(changed))
			}
		})
	}
}
