//go:build unix

package install

import (
	"os"
	"testing"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「丢了执行权限的也算」:「命令或安装程序没了执行权限 → 再贴就能敲」. Oracle: one
// of the installed programs without any execute bit, its content as it was, as
// a backup restored or another disk leaves it; the same release again says
// installed and the owner may run it.
func TestAProgramThatLostItsExecuteBitIsPutRight(t *testing.T) {
	for name, place := range map[string]func(Config) string{
		"the command":   func(c Config) string { return c.Places.Root.Path },
		"the installer": func(c Config) string { return c.Places.Installer.Path },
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
