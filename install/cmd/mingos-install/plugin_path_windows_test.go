//go:build windows

package main

// The Windows half of plugin_path_unix_test.go: the Windows spelling of the
// base directories compiles only on Windows, so the hosted Windows machine
// is this test's witness (intent 2026-12-19「插件前门」怎么做「Windows 那半按系统拆测试文件、由
// 托管的 Windows 那台见证」). Every other test of this package is Unix-only,
// so this file brings its own TestMain.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Intent 测什么「AI 一律用完整路径调 mingos」:「SKILL.md 与 README 写的 Unix、Windows 两条完整路径，逐字等于安装
// 组件按给定 HOME、`LOCALAPPDATA` 算出的落点」.
// Oracle: the installer's layout (layout.Resolve) for a given LOCALAPPDATA;
// the part below it is spelled %LOCALAPPDATA%\… in both the skill and
// README. Every Windows path to the root the two give is judged (review
// r1 M1). Controls: a wrong spelling beside the right one is reported.
func TestSkillAndReadmeGiveTheRootAtTheInstallersWindowsPlace(t *testing.T) {
	const lad = `C:\sample-localappdata`
	pl, err := layout.Resolve(basedir.Env{Home: `C:\sample-home`, LocalAppData: lad})
	if err != nil {
		t.Fatalf("layout.Resolve: %v", err)
	}
	below, ok := strings.CutPrefix(pl.Root, lad+`\`)
	if !ok || below == "" {
		t.Fatalf("the root's place %q is not below LOCALAPPDATA %q", pl.Root, lad)
	}
	want := `%LOCALAPPDATA%\` + below
	// %LOCALAPPDATA% is cmd's spelling, README's and the intent's; neither
	// PowerShell nor Git Bash (the shell of Claude Code's Bash tool on
	// Windows) expands it. Their spellings of the same place are the same
	// path, each built on the same below (review r2 拿不准 1, r3 M3).
	forms := []string{want, `$env:LOCALAPPDATA\` + below, `$LOCALAPPDATA\` + below, `$LOCALAPPDATA/` + strings.ReplaceAll(below, `\`, "/")}
	ok1 := "Run `" + want + " --version`; the installer .\\mingos-install_windows_amd64.exe, mingos_windows_amd64.exe."
	if p := ppWindowsPathProblems(ok1, forms...); len(p) != 0 {
		t.Fatalf("the judge refuses a right text: %q", p)
	}
	for _, f := range forms[1:] {
		if p := ppWindowsPathProblems(ok1+" Or `& \""+f+"\" --version`.", forms...); len(p) != 0 {
			t.Errorf("the judge refuses the spelling %s: %q", f, p)
		}
	}
	for _, bad := range []string{
		ok1 + " Or `$env:USERPROFILE\\Programs\\mingos\\mingos.exe`.",
		ok1 + " Or C:\\Programs\\mingos\\mingos.exe.",
		ok1 + " Or \"$LOCALAPPDATA/mingos/mingos.exe\".",
	} {
		if p := ppWindowsPathProblems(bad, forms...); len(p) == 0 {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	for _, f := range []string{ppSkill, "README.md"} {
		text := ppRepoFile(t, f)
		if !strings.Contains(text, want) {
			t.Errorf("%s does not give the root's full path %s", f, want)
		}
		for _, p := range ppWindowsPathProblems(text, forms...) {
			t.Errorf("%s %s", f, p)
		}
	}
}

// ppWindowsPathProblems judges a text: every Windows path to the root it
// gives (ending in mingos.exe) is one of want.
func ppWindowsPathProblems(text string, want ...string) []string {
	var p []string
	for _, got := range ppRootPaths(text) {
		if strings.HasSuffix(got, ".exe") && !slices.Contains(want, got) {
			p = append(p, fmt.Sprintf("gives the root as %s, not %q", got, want))
		}
	}
	return p
}
