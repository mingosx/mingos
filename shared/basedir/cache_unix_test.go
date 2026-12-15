//go:build unix

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 测什么「补上缓存基准」:「Unix 实现下 `XDG_CACHE_HOME` 设了、空、相对路径三种与家目录
// 回落各断言一遍（相对路径忽略并回显来源）」; 怎么做「Unix 上 `XDG_CACHE_HOME` 是绝对路径就用
// 它、否则家目录下 `.cache`，相对路径照规范忽略并回显来源」.
// Oracle: the XDG Base Directory spec — an absolute XDG_CACHE_HOME is used as
// is; unset or empty falls back to $HOME/.cache; a relative value is invalid
// and ignored. Source names the variable the path came from, Ignored the
// one set but not used. Expected paths written out by hand. The data
// variables sit beside the cache ones in the same Env, so a Cache that reads
// XDG_DATA_HOME (the obvious copy-paste slip) gives a different answer.
func TestUnixCacheBaseFollowsXDGAndFallsBackToHome(t *testing.T) {
	rows := []struct {
		name string
		env  basedir.Env
		want basedir.Dir
	}{
		{"absolute XDG_CACHE_HOME is used as is",
			basedir.Env{Home: "/home/u", XDGCacheHome: "/srv/cache", XDGDataHome: "/srv/data"},
			basedir.Dir{Path: "/srv/cache", Source: "XDG_CACHE_HOME"}},
		{"unset or empty XDG_CACHE_HOME falls back to HOME/.cache",
			basedir.Env{Home: "/home/u", XDGDataHome: "/srv/data"},
			basedir.Dir{Path: "/home/u/.cache", Source: "HOME"}},
		{"relative XDG_CACHE_HOME is ignored, falls back to HOME and says it ignored the variable",
			basedir.Env{Home: "/home/u", XDGCacheHome: "rel/cache"},
			basedir.Dir{Path: "/home/u/.cache", Source: "HOME", Ignored: "XDG_CACHE_HOME"}},
		// The base needs no HOME when XDG_CACHE_HOME holds an absolute path
		// (review r1 L2): an implementation that asks for HOME first fails here.
		{"absolute XDG_CACHE_HOME without HOME",
			basedir.Env{XDGCacheHome: "/srv/cache"},
			basedir.Dir{Path: "/srv/cache", Source: "XDG_CACHE_HOME"}},
		{"LOCALAPPDATA plays no part on Unix",
			basedir.Env{Home: "/home/u", LocalAppData: "/somewhere/else"},
			basedir.Dir{Path: "/home/u/.cache", Source: "HOME"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := basedir.Cache(r.env)
			if err != nil {
				t.Fatalf("Cache(%+v) error %v; want %+v", r.env, err, r.want)
			}
			if got != r.want {
				t.Errorf("Cache(%+v) = %+v; want %+v", r.env, got, r.want)
			}
		})
	}
}

// 测试标准 0.2「这次改动碰到的出错路径，必须问一句测没测」: without HOME and without a usable
// XDG_CACHE_HOME there is nothing to derive the base from; a guessed one
// would put records where nobody looks. Oracle: ErrUnset for a missing HOME,
// ErrNotAbsolute for a relative one, matched by kind; positive control in
// the same test: the same call with an absolute HOME succeeds.
func TestUnixCacheBaseWithoutAUsableHomeIsAnError(t *testing.T) {
	if _, err := basedir.Cache(basedir.Env{Home: "/home/u"}); err != nil {
		t.Fatalf("control: Cache with HOME set failed: %v", err)
	}
	rows := []struct {
		name string
		env  basedir.Env
		want error
	}{
		{"neither set", basedir.Env{}, basedir.ErrUnset},
		{"XDG_CACHE_HOME relative, no HOME", basedir.Env{XDGCacheHome: "rel/cache"}, basedir.ErrUnset},
		{"HOME relative", basedir.Env{Home: "home/u"}, basedir.ErrNotAbsolute},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if _, err := basedir.Cache(r.env); !errors.Is(err, r.want) {
				t.Errorf("Cache(%+v) error %v; want %v", r.env, err, r.want)
			}
		})
	}
}
