package layout_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
)

// Intent 怎么做「落点」:「Windows 上 basedir 给 `%LOCALAPPDATA%\Programs`，根落在它下面的
// `mingos\mingos.exe`，安装程序落在数据基准下 `mingos\programs\mingos-install.exe`——系统之间
// 不同的拼法写在安装组件里按系统分的文件中，只编不跑」; 测什么「Windows 只编不跑」:「在 Mac 上断言
// Windows 那一格落点」; [裁] 2026-12-16 00:51 ③: the spelling of each system is
// plain data, so the Windows one is checked here, on a Mac. The record and
// the lock sit where 怎么做 puts them on every system
// (「安装记录在数据基准下 `mingos/install/receipt.json`」「锁是缓存基准下
// `mingos/install.lock`」). The fixed release directory is no longer the
// installer's to spell: intent 2026-12-18「安装程序里写死的开发机路径…改成指向 README
// 那条路」took it out of the installer's hints, its only reader (the
// release tool spells it from install/contract).
// Oracle: the intent's paths, split into elements by hand. The Unix
// spelling is what every end-to-end test of the installer lands on, so it is
// not repeated here.
func TestWindowsSpellingPutsTheRootUnderProgramsAndTheInstallerUnderData(t *testing.T) {
	want := layout.Spelling{
		Root:      []string{"mingos", "mingos.exe"},
		Installer: []string{"mingos", "programs", "mingos-install.exe"},
		Receipt:   []string{"mingos", "install", "receipt.json"},
		Lock:      []string{"mingos", "install.lock"},
	}
	got := layout.Windows()
	for name, pair := range map[string][2][]string{
		"Root": {got.Root, want.Root}, "Installer": {got.Installer, want.Installer}, "Receipt": {got.Receipt, want.Receipt},
		"Lock": {got.Lock, want.Lock},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("Windows().%s = %q; want %q", name, pair[0], pair[1])
		}
	}
}

// Intent 怎么做「把要装的全部放进各自目标同目录的临时文件（固定名字只出自代码里一处定义、不以 `.json`
// 结尾——根只读 `.json`…）」. Oracle: three properties of the name, for each
// kind of target — the components directory's install.json among them:
// beside the target (same directory), not the target, not ending in .json;
// and fixed (two calls agree), so that a later run finds and clears it.
func TestTempNameStaysBesideTheTargetIsFixedAndNeverEndsInJSON(t *testing.T) {
	for _, target := range []string{
		"/home/u/.local/bin/mingos",
		"/home/u/.local/share/mingos/programs/mingos-install",
		"/home/u/.local/share/mingos/components/install.json",
		"/home/u/.local/share/mingos/install/receipt.json",
	} {
		tmp := layout.TempName(target)
		switch {
		case filepath.Dir(tmp) != filepath.Dir(target):
			t.Errorf("TempName(%q) = %q; want a file in %s", target, tmp, filepath.Dir(target))
		case tmp == target:
			t.Errorf("TempName(%q) is the target itself", target)
		case strings.HasSuffix(tmp, ".json"):
			t.Errorf("TempName(%q) = %q ends in .json: the root would read it as a manifest", target, tmp)
		case layout.TempName(target) != tmp:
			t.Errorf("TempName(%q) is not fixed: two calls differ", target)
		}
	}
}
