//go:build unix

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 怎么做「落点」:「根在 Unix 上是 `~/.local/bin/mingos`（`shared/basedir` 新加一个取
// 用户程序目录的基准函数，只给基准，挨着数据与缓存基准放）」.
// Oracle: the XDG Base Directory specification names $HOME/.local/bin for
// user executables and gives it no variable — so only HOME counts, the
// data and cache variables play no part, and without an absolute HOME there
// is nothing to build it on (the same error kinds Data reports). Expected
// paths are written out by hand. Positive control in the same table: the
// row with HOME succeeds, so the error rows fail for the reason named.
func TestUnixProgramsBaseIsHomeLocalBinWhateverTheXDGVariablesSay(t *testing.T) {
	good := []struct {
		name string
		env  basedir.Env
	}{
		{"HOME alone", basedir.Env{Home: "/home/u"}},
		{"XDG data and cache variables set play no part", basedir.Env{Home: "/home/u", XDGDataHome: "/srv/data", XDGCacheHome: "/srv/cache"}},
		{"LOCALAPPDATA plays no part on Unix", basedir.Env{Home: "/home/u", LocalAppData: "/somewhere/else"}},
	}
	for _, r := range good {
		t.Run(r.name, func(t *testing.T) {
			got, err := basedir.Programs(r.env)
			if err != nil || got.Path != "/home/u/.local/bin" || got.Source != "HOME" || got.Ignored != "" {
				t.Errorf("Programs(%+v) = %+v, %v; want Path /home/u/.local/bin from HOME, nothing ignored", r.env, got, err)
			}
		})
	}
	bad := []struct {
		name string
		env  basedir.Env
		want error
	}{
		{"no HOME, even with XDG_DATA_HOME", basedir.Env{XDGDataHome: "/srv/data"}, basedir.ErrUnset},
		{"relative HOME", basedir.Env{Home: "home/u"}, basedir.ErrNotAbsolute},
	}
	for _, r := range bad {
		t.Run(r.name, func(t *testing.T) {
			if _, err := basedir.Programs(r.env); !errors.Is(err, r.want) {
				t.Errorf("Programs(%+v) error %v; want %v", r.env, err, r.want)
			}
		})
	}
}
