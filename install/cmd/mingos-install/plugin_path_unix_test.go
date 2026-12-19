//go:build unix

package main

// The full paths the plugin's skill and README give for the root, against
// the place the installer itself puts it (intent 2026-12-19「插件前门」).
// The Windows half is plugin_path_windows_test.go: the Windows spelling of
// the base directories compiles only there, so the hosted Windows machine
// is its witness; here it is listed as excluded by the platform.

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

// ppRepoFile reads a file of the repository, by its slash path below the
// repository root (three levels above this package).
func ppRepoFile(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s cannot be read: %v", rel, err)
	}
	return string(data)
}

const ppSkill = "plugins/luban/skills/mingos/SKILL.md"

// Intent 测什么「AI 一律用完整路径调 mingos」:「SKILL.md 与 README 写的 Unix、Windows 两条完整路径，逐字等于安装
// 组件按给定 HOME、`LOCALAPPDATA` 算出的落点」; 怎么做「测试里不写死 `.local`，从代码算」.
// Oracle: the installer's layout (layout.Resolve) for a given HOME; the
// part below HOME is spelled $HOME/… in the skill (what a shell expands)
// and ~/… in README (what README already writes).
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
	if skill, want := ppRepoFile(t, ppSkill), "$HOME/"+below; !strings.Contains(skill, want) {
		t.Errorf("SKILL.md does not give the root's full path %s", want)
	}
	if readme, want := ppRepoFile(t, "README.md"), "~/"+below; !strings.Contains(readme, want) {
		t.Errorf("README does not give the root's full path %s", want)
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
		if !strings.Contains(skill, "`"+f+"`") {
			t.Errorf("SKILL.md does not name the field `%s`", f)
		}
	}
}
