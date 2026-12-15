//go:build windows

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 测什么「补上缓存基准」:「Windows 实现 `%LOCALAPPDATA%` 缺席与非绝对路径响亮报错（在
// Mac 上断言 Unix，Windows 那份只编）」. Compiled on a Mac by the repository's
// Windows vet; it runs on a real Windows machine.
// Oracle: 怎么做「Windows 上 `%LOCALAPPDATA%`，不是绝对路径响亮报错」— only
// %LOCALAPPDATA% counts, XDG variables are ignored; missing or not absolute
// (a drive-relative C:rel included) is an error matched by its kind.
func TestWindowsCacheBaseIsLocalAppDataOrALoudError(t *testing.T) {
	good, err := basedir.Cache(basedir.Env{LocalAppData: `C:\Users\u\AppData\Local`, XDGCacheHome: `C:\elsewhere`})
	if err != nil {
		t.Fatalf("Cache with an absolute LOCALAPPDATA: %v", err)
	}
	if good.Path != `C:\Users\u\AppData\Local` || good.Source != "LOCALAPPDATA" {
		t.Errorf("Cache = %+v; want Path C:\\Users\\u\\AppData\\Local from LOCALAPPDATA", good)
	}
	rows := []struct {
		name string
		env  basedir.Env
		want error
	}{
		{"LOCALAPPDATA missing", basedir.Env{Home: `C:\Users\u`, XDGCacheHome: `C:\elsewhere`}, basedir.ErrUnset},
		{"LOCALAPPDATA relative", basedir.Env{LocalAppData: `AppData\Local`}, basedir.ErrNotAbsolute},
		{"LOCALAPPDATA drive-relative C:rel", basedir.Env{LocalAppData: `C:rel`}, basedir.ErrNotAbsolute},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if _, err := basedir.Cache(r.env); !errors.Is(err, r.want) {
				t.Errorf("Cache(%+v) error %v; want %v", r.env, err, r.want)
			}
		})
	}
}
