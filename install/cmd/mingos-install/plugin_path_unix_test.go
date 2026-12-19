//go:build unix

package main

// The full paths the plugin's skill and README give for the root, against
// the place the installer itself puts it (intent 2026-12-19「插件前门」).
// The Windows half is plugin_path_windows_test.go: the Windows spelling of
// the base directories compiles only there, so the hosted Windows machine
// is its witness; here it is listed as excluded by the platform.

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/root/contract"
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
// part below HOME is spelled $HOME/… in the skill (what a shell expands)
// and ~/… or $HOME/… in README (README already writes ~/…). Every path to
// the root the two give is judged, not only that the right one is there
// (review r1 M1). Controls: a text with the right path and a wrong one
// beside it is reported; the right one with a name that only starts with
// mingos, the repository, the release address, a relative path and a
// Windows directory ending in mingos beside it passes.
func TestSkillAndReadmeGiveTheRootAtTheInstallersUnixPlace(t *testing.T) {
	const home = "/sample-home"
	pl, err := layout.Resolve(basedir.Env{Home: home})
	if err != nil {
		t.Fatalf("layout.Resolve: %v", err)
	}
	below, ok := strings.CutPrefix(pl.Root, home+"/")
	if !ok || below == "" {
		t.Fatalf("the root's place %q is not below HOME %q", pl.Root, home)
	}
	skillPath, readmePath := "$HOME/"+below, "~/"+below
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
	skill, readme := ppRepoFile(t, ppSkill), ppRepoFile(t, "README.md")
	if !strings.Contains(skill, skillPath) {
		t.Errorf("SKILL.md does not give the root's full path %s", skillPath)
	}
	if !strings.Contains(readme, readmePath) {
		t.Errorf("README does not give the root's full path %s", readmePath)
	}
	for _, p := range ppUnixPathProblems(skill, skillPath) {
		t.Errorf("SKILL.md %s", p)
	}
	for _, p := range ppUnixPathProblems(readme, readmePath, skillPath) {
		t.Errorf("README %s", p)
	}
}

// ppTag is the JSON name of field of the struct type of v.
func ppTag(t *testing.T, v any, field string) string {
	t.Helper()
	f, ok := reflect.TypeOf(v).FieldByName(field)
	if !ok {
		t.Fatalf("%T has no field %s", v, field)
	}
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		t.Fatalf("%T.%s has no JSON name", v, field)
	}
	return name
}

// Intent 怎么做「先用完整路径…跑 `--version`——回 JSON 就报 version、commit、modified」「装完读安装程序输出的
// `places.root`、`on_path`」.
// Oracle: the JSON names in the types the root's --version and the
// installer's install print (contract.Identity, install.Result), so a
// skill naming a field the programs do not print is caught, and so is a
// rename of the field that leaves the skill behind.
func TestSkillNamesTheFieldsTheRootAndTheInstallerPrint(t *testing.T) {
	var res install.Result
	places := ppTag(t, res, "Places")
	fields := []string{
		ppTag(t, res, "OnPath"),
		places + "." + ppTag(t, res.Places, "Root"),
		ppTag(t, contract.Identity{}, "Version"),
		ppTag(t, contract.Identity{}, "Commit"),
		ppTag(t, contract.Identity{}, "Modified"),
	}
	skill := ppRepoFile(t, ppSkill)
	for _, f := range fields {
		// The name as a word of its own, however it is set (review r1 L3):
		// `on_path`, .places.root, plain text.
		if !regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(f) + `([^A-Za-z0-9_]|$)`).MatchString(skill) {
			t.Errorf("SKILL.md does not name the field %s", f)
		}
	}
}
