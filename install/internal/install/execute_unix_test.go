//go:build unix

package install

import (
	"errors"
	"os"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// A home restored from a backup may have lost every execute bit: the next line
// must put it right, not say that all is there already.
func TestAProgramThatLostItsExecuteBitIsPutRight(t *testing.T) {
	for name, place := range map[string]func(Config) string{
		"the command":   func(c Config) string { return c.command() },
		"the installer": func(c Config) string { return c.installer() },
	} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			put(t, c, releaseOf("A"))
			if err := os.Chmod(place(c), 0o644); err != nil {
				t.Fatal(err)
			}
			if outcome, err := words["install"](c, releaseOf("A")); err != nil || outcome != Installed {
				t.Errorf("got %q, %v; want %q", outcome, err, Installed)
			}
			holdsAll(t, c, releaseOf("A"))
			if info, err := os.Stat(place(c)); err != nil || info.Mode()&0o100 == 0 {
				t.Errorf("%s is still not to be run: %v, %v", place(c), info.Mode(), err)
			}
		})
	}
}

// Nobody may be told that mingos is gone while its command, which could not be
// looked at, is still there.
func TestAnUninstallThatCannotReadTheCommandFails(t *testing.T) {
	c := homeIn(t, t.TempDir())
	put(t, c, releaseOf("A"))
	if err := os.Chmod(c.command(), 0); err != nil {
		t.Fatal(err)
	}
	var e *cli.Error
	if r, err := Uninstall(c); !errors.As(err, &e) || e.Code != "io_failed" {
		t.Errorf("got %q, %v; want io_failed", r.Outcome, err)
	}
}
