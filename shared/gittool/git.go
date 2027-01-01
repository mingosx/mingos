// Package gittool finds the same Git when installing and when working in a space.
package gittool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

const downloads = "https://git-scm.com/downloads"

var Unavailable = cli.Code{Code: "git_unavailable", Meaning: "Git is unavailable", Hint: "install Git from " + downloads + " and try again"}
var missing = Unavailable.Fail(nil, "could not run Git")

func Find(pathList string, env []string) (string, error) {
	return run(pathList, env, false, "git", "--version")
}

func run(pathList string, env []string, terminal bool, name string, args ...string) (string, error) {
	dirs, program := filepath.SplitList(pathList), name
	if runtime.GOOS == "windows" {
		program += ".exe"
		if name == "git" {
			dirs = append(dirs, basedir.GitPaths(env)...)
		}
	}
	var failure error = missing
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, program)
		if st, err := os.Lstat(p); os.IsNotExist(err) || err == nil && st.IsDir() {
			continue
		}
		// Apple's stub can open a window even for --version.
		if runtime.GOOS == "darwin" && p == basedir.SystemGit {
			if _, err := run(pathList, env, false, "xcode-select", "-p"); err != nil {
				continue
			}
		}
		if failure = execute(p, env, terminal, args); failure == nil || name != "git" {
			return p, failure
		}
	}
	return "", failure
}

func execute(p string, env []string, terminal bool, args []string) error {
	ctx := context.Background()
	// Don't kill a package manager halfway through its transaction.
	if args[0] != "install" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.Env, cmd.WaitDelay = env, 5*time.Second
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if terminal {
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	}
	if err := cmd.Run(); err != nil {
		return Unavailable.Fail(nil, "%s: %v %s", p, err, strings.TrimSpace(out.String()))
	}
	return nil
}

func Ensure(pathList string, env []string, terminal bool) error {
	_, err := Find(pathList, env)
	if err != missing || runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return err
	}
	if terminal {
		os.Stderr.WriteString("  Installing Git for space\n")
	}
	if runtime.GOOS == "windows" {
		_, err = run(pathList, env, terminal, "winget", "install", "--exact", "--id", "Git.Git", "--source", "winget", "--no-upgrade", "--disable-interactivity")
	} else if _, err = run(pathList, env, terminal, "brew", "install", "git"); err == missing {
		if _, err = run(pathList, env, terminal, "xcode-select", "--install"); err == nil {
			e := Unavailable.Fail(nil, "requested Apple's developer tools for Git. Installation is not complete")
			e.Hint = "click Install, then tell your assistant when it finishes"
			return e
		}
	}
	if err == nil {
		_, err = Find(pathList, env)
	}
	if e, ok := err.(*cli.Error); ok {
		failed := *e // missing is shared with callers that only look for Git.
		failed.Hint = "Nothing was replaced in mingos. Allow Git to finish installing or install it from " + downloads + ", then paste the same line again"
		return &failed
	}
	return err
}
