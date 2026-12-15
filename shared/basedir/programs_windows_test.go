//go:build windows

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 怎么做「落点」:「Windows 上 basedir 给 `%LOCALAPPDATA%\Programs`」; 「Windows 只编不跑」.
// Compiled on a Mac by the repository's Windows vet; it runs on a real
// Windows machine. Oracle: the intent's path, and Data's rule for
// %LOCALAPPDATA% (missing or not absolute is an error of that kind).
func TestWindowsProgramsBaseIsLocalAppDataPrograms(t *testing.T) {
	good, err := basedir.Programs(basedir.Env{LocalAppData: `C:\Users\u\AppData\Local`, Home: `C:\Users\u`})
	if err != nil || good.Path != `C:\Users\u\AppData\Local\Programs` || good.Source != "LOCALAPPDATA" {
		t.Errorf("Programs = %+v, %v; want C:\\Users\\u\\AppData\\Local\\Programs from LOCALAPPDATA", good, err)
	}
	for name, r := range map[string]struct {
		env  basedir.Env
		want error
	}{
		"LOCALAPPDATA missing":              {basedir.Env{Home: `C:\Users\u`}, basedir.ErrUnset},
		"LOCALAPPDATA drive-relative C:rel": {basedir.Env{LocalAppData: `C:rel`}, basedir.ErrNotAbsolute},
	} {
		if _, err := basedir.Programs(r.env); !errors.Is(err, r.want) {
			t.Errorf("%s: Programs(%+v) error %v; want %v", name, r.env, err, r.want)
		}
	}
}
