//go:build windows

package layout_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「盘上最后的样子」:「每个位置按字面写死，三个系统；Windows 上 `HOME` 指别处 → 不变；
// `USERPROFILE` 缺了或不是绝对路径 → 报错」. Oracle: the paths written out by
// hand, HOME naming another place; without a usable USERPROFILE or
// LOCALAPPDATA the kind of the error, no guess.
func TestThePlacesAreFixedBelowUserProfileAndLocalAppData(t *testing.T) {
	const user, local = `C:\Users\u`, `C:\Users\u\AppData\Local`
	p, err := layout.Resolve(basedir.Env{Home: `C:\elsewhere`, LocalAppData: local, UserProfile: user})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]layout.Program{}
	for _, program := range p.Programs {
		at[program.Name] = program
	}
	for _, x := range [][2]string{
		{at["mingos"].Path, `C:\Users\u\AppData\Local\Programs\mingos\mingos.exe`},
		{at["mingos-install"].Path, `C:\Users\u\.mingos\bin\mingos-install.exe`},
		{at["mingos-install"].Manifest, `C:\Users\u\.mingos\bin\install.json`},
		{p.Lock, `C:\Users\u\.mingos\bin\install.lock`},
	} {
		if x[0] != x[1] {
			t.Errorf("%s; want %s", x[0], x[1])
		}
	}
	for _, bad := range []struct {
		env  basedir.Env
		want error
	}{
		{basedir.Env{Home: user, LocalAppData: local}, basedir.ErrUnset},
		{basedir.Env{Home: user, LocalAppData: local, UserProfile: `Users\u`}, basedir.ErrNotAbsolute},
		{basedir.Env{Home: user, LocalAppData: local, UserProfile: `C:rel`}, basedir.ErrNotAbsolute}, // drive-relative
		{basedir.Env{Home: user, UserProfile: user}, basedir.ErrUnset},
		{basedir.Env{Home: user, UserProfile: user, LocalAppData: `AppData\Local`}, basedir.ErrNotAbsolute},
		{basedir.Env{Home: user, UserProfile: user, LocalAppData: `C:rel`}, basedir.ErrNotAbsolute},
	} {
		if _, err := layout.Resolve(bad.env); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v; want %v", bad.env, err, bad.want)
		}
	}
}
