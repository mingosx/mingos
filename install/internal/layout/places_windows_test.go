//go:build windows

package layout_test

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// As on Unix, below USERPROFILE and LOCALAPPDATA. HOME names another place here:
// Git Bash sets one of its own.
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
