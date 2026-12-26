//go:build windows

package layout_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 2026-12-26 干净的开局 怎么做「位置住 `shared/basedir`，Unix 只读 `HOME`」, 他要什么「路径就是今天没设变
// 量时的那几个；Windows 不变」. Oracle: the paths written out by hand; without a
// usable LOCALAPPDATA the kind of the error, no guess.
func TestThePlacesAreFixedBelowLocalAppData(t *testing.T) {
	p, err := layout.Resolve(basedir.Env{Home: `C:\elsewhere`, LocalAppData: `C:\Users\u\AppData\Local`})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range [][2]string{
		{p.Root.Path, `C:\Users\u\AppData\Local\Programs\mingos\mingos.exe`},
		{p.Installer.Path, `C:\Users\u\AppData\Local\mingos\programs\mingos-install.exe`},
		{p.Installer.Manifest, `C:\Users\u\AppData\Local\mingos\components\install.json`},
		{p.Receipt, `C:\Users\u\AppData\Local\mingos\install\receipt.json`},
		{p.Lock, `C:\Users\u\AppData\Local\mingos\install.lock`},
	} {
		if x[0] != x[1] {
			t.Errorf("%s; want %s", x[0], x[1])
		}
	}
	for _, bad := range []struct {
		env  basedir.Env
		want error
	}{
		{basedir.Env{Home: `C:\elsewhere`}, basedir.ErrUnset},
		{basedir.Env{LocalAppData: `AppData\Local`}, basedir.ErrNotAbsolute},
		{basedir.Env{LocalAppData: `C:rel`}, basedir.ErrNotAbsolute}, // drive-relative
	} {
		if _, err := layout.Resolve(bad.env); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v; want %v", bad.env, err, bad.want)
		}
	}
}
