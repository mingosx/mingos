//go:build unix

package layout_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// Intent 2026-12-26 干净的开局 怎么做「位置住 `shared/basedir`，Unix 只读 `HOME`」, 他要什么「路径就是今天没设变
// 量时的那几个；Windows 不变」. Oracle: the paths written out by hand; without a
// usable HOME the kind of the error, no guess.
func TestThePlacesAreFixedBelowHome(t *testing.T) {
	p, err := layout.Resolve(basedir.Env{Home: "/home/u", LocalAppData: "/elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range [][2]string{
		{p.Root.Path, "/home/u/.local/bin/mingos"},
		{p.Installer.Path, "/home/u/.local/share/mingos/programs/mingos-install"},
		{p.Installer.Manifest, "/home/u/.local/share/mingos/components/install.json"},
		{p.Receipt, "/home/u/.local/share/mingos/install/receipt.json"},
		{p.Lock, "/home/u/.cache/mingos/install.lock"},
	} {
		if x[0] != x[1] {
			t.Errorf("%s; want %s", x[0], x[1])
		}
	}
	for _, bad := range []struct {
		env  basedir.Env
		want error
	}{
		{basedir.Env{LocalAppData: "/elsewhere"}, basedir.ErrUnset},
		{basedir.Env{Home: "home/u"}, basedir.ErrNotAbsolute},
	} {
		if _, err := layout.Resolve(bad.env); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v; want %v", bad.env, err, bad.want)
		}
	}
}
