//go:build unix

package layout_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// An installer that looks elsewhere than the last one did neither updates nor
// uninstalls what is there; and without a usable HOME it must not guess.
func TestThePlacesAreFixedBelowHome(t *testing.T) {
	p, err := layout.Resolve(basedir.Env{Home: "/home/u", LocalAppData: "/elsewhere", UserProfile: "/elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]layout.Program{}
	for _, program := range p.Programs {
		at[program.Name] = program
	}
	for _, x := range [][2]string{
		{at["mingos"].Path, "/home/u/.local/bin/mingos"},
		{at["mingos-install"].Path, "/home/u/.mingos/bin/mingos-install"},
		{at["mingos-install"].Manifest, "/home/u/.mingos/bin/install.json"},
	} {
		if x[0] != x[1] {
			t.Errorf("%s; want %s", x[0], x[1])
		}
	}
	for _, bad := range []struct {
		env  basedir.Env
		want error
	}{
		{basedir.Env{LocalAppData: "/elsewhere", UserProfile: "/elsewhere"}, basedir.ErrUnset},
		{basedir.Env{Home: "home/u"}, basedir.ErrNotAbsolute},
	} {
		if _, err := layout.Resolve(bad.env); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v; want %v", bad.env, err, bad.want)
		}
	}
}
