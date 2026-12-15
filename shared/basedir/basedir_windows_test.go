//go:build windows

package basedir_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
)

// Intent, 测什么「取基准目录的小函数」:「Windows 实现 `%LOCALAPPDATA%` 缺席与非绝对路径（含
// `C:rel`）响亮报错——在 Mac 上断言 Unix，Windows 那份只编」. This file is only
// compiled on a Mac (GOOS=windows go vet in the repository checks); it runs
// on a real Windows machine.
// Oracle: plan R3 — Windows takes only %LOCALAPPDATA%, ignores XDG
// variables, and a missing or non-absolute value is an error, matched by
// its kind.
func TestWindowsDataBaseIsLocalAppDataOrALoudError(t *testing.T) {
	good, err := basedir.Data(basedir.Env{LocalAppData: `C:\Users\u\AppData\Local`, XDGDataHome: `C:\elsewhere`})
	if err != nil {
		t.Fatalf("Data with an absolute LOCALAPPDATA: %v", err)
	}
	if good.Path != `C:\Users\u\AppData\Local` || good.Source != "LOCALAPPDATA" {
		t.Errorf("Data = %+v; want Path C:\\Users\\u\\AppData\\Local from LOCALAPPDATA", good)
	}
	rows := []struct {
		name string
		env  basedir.Env
		want error
	}{
		{"LOCALAPPDATA missing", basedir.Env{Home: `C:\Users\u`}, basedir.ErrUnset},
		{"LOCALAPPDATA relative", basedir.Env{LocalAppData: `AppData\Local`}, basedir.ErrNotAbsolute},
		{"LOCALAPPDATA drive-relative C:rel", basedir.Env{LocalAppData: `C:rel`}, basedir.ErrNotAbsolute},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if _, err := basedir.Data(r.env); !errors.Is(err, r.want) {
				t.Errorf("Data(%+v) error %v; want %v", r.env, err, r.want)
			}
		})
	}
}
