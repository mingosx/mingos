//go:build unix

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent, 测什么「取基准目录的小函数」:「Unix 实现下 `XDG_DATA_HOME` 设了、空、相对路径三种与
// 家目录回落各断言一遍（相对路径照规范忽略并回显来源）」; plan R2/R3.
// Oracle: the XDG Base Directory spec — an absolute XDG_DATA_HOME is used as
// is; unset or empty falls back to $HOME/.local/share; a relative value is
// invalid and ignored. Source must name the variable the path came from and
// Ignored the variable that was set but not used. The expected paths are
// written out by hand, not computed with the code under test. The Input
// cannot tell unset from empty (both are ""), which is what the spec wants:
// one row covers both.
func TestUnixDataBaseFollowsXDGAndFallsBackToHome(t *testing.T) {
	rows := []struct {
		name string
		env  basedir.Env
		want basedir.Dir
	}{
		{"absolute XDG_DATA_HOME is used as is",
			basedir.Env{Home: "/home/u", XDGDataHome: "/srv/data"},
			basedir.Dir{Path: "/srv/data", Source: "XDG_DATA_HOME"}},
		{"unset or empty XDG_DATA_HOME falls back to HOME/.local/share",
			basedir.Env{Home: "/home/u", XDGDataHome: ""},
			basedir.Dir{Path: "/home/u/.local/share", Source: "HOME"}},
		{"relative XDG_DATA_HOME is ignored, falls back to HOME and says it ignored the variable",
			basedir.Env{Home: "/home/u", XDGDataHome: "rel/data"},
			basedir.Dir{Path: "/home/u/.local/share", Source: "HOME", Ignored: "XDG_DATA_HOME"}},
		{"LOCALAPPDATA plays no part on Unix",
			basedir.Env{Home: "/home/u", LocalAppData: "/somewhere/else"},
			basedir.Dir{Path: "/home/u/.local/share", Source: "HOME"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := basedir.Data(r.env)
			if err != nil {
				t.Fatalf("Data(%+v) error %v; want %+v", r.env, err, r.want)
			}
			if got.Path != r.want.Path || got.Source != r.want.Source || got.Ignored != r.want.Ignored {
				t.Errorf("Data(%+v) = %+v; want %+v", r.env, got, r.want)
			}
		})
	}
}

// 测试标准 0.2「这次改动碰到的出错路径，必须问一句测没测」 (review r1 M11): on Unix the
// fallback needs HOME; without it, and without a usable XDG_DATA_HOME, there
// is nothing to derive the base from and a guessed one would put the
// components somewhere nobody looks. Oracle: ErrUnset, matched by kind;
// positive control in the same test: the same call with HOME present
// succeeds.
func TestUnixDataBaseWithoutHomeOrUsableXDGIsAnError(t *testing.T) {
	if _, err := basedir.Data(basedir.Env{Home: "/home/u"}); err != nil {
		t.Fatalf("control: Data with HOME set failed: %v", err)
	}
	for name, env := range map[string]basedir.Env{
		"neither set":                     {},
		"XDG_DATA_HOME relative, no HOME": {XDGDataHome: "rel/data"},
	} {
		if _, err := basedir.Data(env); !errors.Is(err, basedir.ErrUnset) {
			t.Errorf("%s: Data(%+v) error %v; want basedir.ErrUnset", name, env, err)
		}
	}
}
