//go:build darwin || windows

package install

import (
	"errors"
	"runtime"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「再贴一次那一行救得回」:「装与卸真的半路失败 → 报错、不退 0，松开后再贴、再卸都
// 成」. The steps test walks the steps itself; this is the words' own way
// through them. Oracle: each installed file in turn can be neither replaced
// nor removed (pin), so that a word fails there, whatever it did before:
// io_failed, or in_use where Windows will not remove a file someone holds
// open. Let go, the line pasted next puts its release in
// place, and an uninstall leaves the home as it was. On macOS and Windows
// only: an ordinary user of Linux can pin no file.
func TestAWordThatFailsHalfWayIsRescuedByTheNextLine(t *testing.T) {
	for name, word := range words {
		for stuck, place := range map[string]func(Config) string{
			"the root":      func(c Config) string { return c.Places.Root.Path },
			"the installer": func(c Config) string { return c.Places.Installer.Path },
			"the manifest":  func(c Config) string { return c.Places.Installer.Manifest },
		} {
			for line, paste := range lines {
				t.Run(name+" stuck at "+stuck+", then "+line, func(t *testing.T) {
					dir := t.TempDir()
					c := homeIn(t, dir)
					before := tree(t, dir)
					put(t, c, releaseOf("A"))
					unpin := pin(t, place(c))
					outcome, err := word(c, releaseOf("B"))
					var e *cli.Error
					want := "io_failed"
					if runtime.GOOS == "windows" && name == "uninstall" {
						want = "in_use"
					}
					if !errors.As(err, &e) || e.Code != want {
						t.Errorf("got %q, %v; want %s", outcome, err, want)
					}
					unpin()
					paste(t, c)
					if _, err := Uninstall(c); err != nil {
						t.Fatal(err)
					}
					sameTree(t, before, tree(t, dir))
				})
			}
		}
	}
}
