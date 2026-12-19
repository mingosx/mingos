//go:build windows

package main

// The Windows half of plugin_path_unix_test.go: the Windows spelling of the
// base directories compiles only on Windows, so the hosted Windows machine
// is this test's witness (intent 2026-12-19「插件前门」怎么做「Windows 那半按系统拆测试文件、由
// 托管的 Windows 那台见证」). Every other test of this package is Unix-only,
// so this file brings its own TestMain.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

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

// Intent 测什么「AI 一律用完整路径调 mingos」:「SKILL.md 与 README 写的 Unix、Windows 两条完整路径，逐字等于安装
// 组件按给定 HOME、`LOCALAPPDATA` 算出的落点」.
// Oracle: the installer's layout (layout.Resolve) for a given LOCALAPPDATA;
// the part below it is spelled %LOCALAPPDATA%\… in both the skill and
// README.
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
	for _, f := range []string{"plugins/luban/skills/mingos/SKILL.md", "README.md"} {
		if !strings.Contains(ppRepoFile(t, f), want) {
			t.Errorf("%s does not give the root's full path %s", f, want)
		}
	}
}
