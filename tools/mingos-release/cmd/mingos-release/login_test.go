//go:build linux || (unix && releasetests)

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
)

// bdLoginHome is the one file the machine account's login is written out
// in.
const bdLoginHome = "tools/mingos-release/internal/github/github.go"

// bdFilesHolding lists the files of git ls-files, in the repository at
// root, whose content holds s.
func bdFilesHolding(t *testing.T, root, s string) []string {
	t.Helper()
	cmd := exec.Command(gitBin(), "-C", root, "ls-files", "-z")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files in %s: %v", root, err)
	}
	var hits []string
	for _, rel := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			if os.IsNotExist(err) {
				continue // deleted in the working tree, not yet committed
			}
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(s)) {
			hits = append(hits, rel)
		}
	}
	slices.Sort(hits)
	return hits
}

// Intent 怎么做「这次运行的发起人……是工作室机器号（登录名只住一处，`AGENTS.md` 指向它）」; the tree's
// public-repo rule (登录名「只住一处」).
// Oracle: git's own list of tracked files, each file's working-tree
// content searched for the login (taken from the constant, never written
// out here): the search finds the constant's own file — a known positive,
// so a search that finds nothing is not read as a pass — and no other.
func TestTheMachineLoginIsWrittenOutInOneFileOnly(t *testing.T) {
	t.Parallel()
	if github.MachineLogin == "" {
		t.Fatal("github.MachineLogin is empty")
	}
	hits := bdFilesHolding(t, projectRoot(t), github.MachineLogin)
	if !slices.Contains(hits, bdLoginHome) {
		t.Fatalf("the search for the login finds %q, not its own file %s: the search does not work", hits, bdLoginHome)
	}
	if !slices.Equal(hits, []string{bdLoginHome}) {
		t.Errorf("the machine account's login is written out in %q; want only %s (the others name github.MachineLogin)", hits, bdLoginHome)
	}
}
