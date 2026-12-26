//go:build unix

package main

// The full path the plugin's skill gives for the root, against the place
// the installer itself puts it (intent 2026-12-19「插件前门」).
// The Windows half is plugin_path_windows_test.go: the Windows spelling of
// the base directories compiles only there, so the hosted Windows machine
// is its witness; here it is listed as excluded by the platform.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// ppUnixPathProblems judges a text: every Unix path to the root it gives
// (not ending in .exe; the Windows ones are plugin_path_windows_test.go's)
// is one of want.
func ppUnixPathProblems(text string, want ...string) []string {
	var p []string
	for _, got := range ppRootPaths(text) {
		if !strings.HasSuffix(got, ".exe") && !slices.Contains(want, got) {
			p = append(p, fmt.Sprintf("gives the root as %s, not %q", got, want))
		}
	}
	return p
}

// Intent 测什么「AI 一律用完整路径调 mingos」:「SKILL.md 与 README 写的 Unix、Windows 两条完整路径，逐字等于安装
// 组件按给定 HOME、`LOCALAPPDATA` 算出的落点」; 怎么做「测试里不写死 `.local`，从代码算」.
// Oracle: the installer's layout (layout.Resolve) for a given HOME; the
// part below HOME is spelled $HOME/… in the skill (what a shell expands);
// README names no place any more (intent 2026-12-26). Every path to the
// root it gives is judged, not only that the right one is there (review r1
// M1). Controls: a text with the right path and a wrong one
// beside it is reported; the right one with a name that only starts with
// mingos, the repository, the release address, a relative path and a
// Windows directory ending in mingos beside it passes.
func TestSkillGivesTheRootAtTheInstallersUnixPlace(t *testing.T) {
	t.Parallel()
	const home = "/sample-home"
	pl, err := layout.Resolve(basedir.Env{Home: home})
	if err != nil {
		t.Fatalf("layout.Resolve: %v", err)
	}
	below, ok := strings.CutPrefix(pl.Root.Path, home+"/")
	if !ok || below == "" {
		t.Fatalf("the root's place %q is not below HOME %q", pl.Root.Path, home)
	}
	skillPath := "$HOME/" + below
	ok1 := "Run `" + skillPath + " --version`; files in ~/mingos-download, the installer ./mingos-install_darwin_arm64, " +
		"the repository github.com/mingosx/mingos, https://github.com/mingosx/mingos/releases/latest, " +
		"the skill in skills/mingos, on Windows the directory %LOCALAPPDATA%\\Programs\\mingos."
	if p := ppUnixPathProblems(ok1, skillPath); len(p) != 0 {
		t.Fatalf("the judge refuses a right text: %q", p)
	}
	for _, bad := range []string{
		ok1 + "\n\n```sh\n~/bin/mingos --version\n```\n",
		ok1 + " Or \"${HOME}/" + below + "\".",
		ok1 + " Or /usr/local/bin/mingos.",
	} {
		if p := ppUnixPathProblems(bad, skillPath); len(p) == 0 {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	skill := ppRepoFile(t, ppSkill)
	if !strings.Contains(skill, skillPath) {
		t.Errorf("SKILL.md does not give the root's full path %s", skillPath)
	}
	for _, p := range ppUnixPathProblems(skill, skillPath) {
		t.Errorf("SKILL.md %s", p)
	}
}
