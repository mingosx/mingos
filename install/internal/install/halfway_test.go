//go:build darwin || windows

package install

import (
	"errors"
	"testing"

	"github.com/mingosx/mingos/install/internal/program"
)

// Intent 2026-12-26 干净的开局 测什么「换到一半出事的」:「装与卸各有一步做不成 → 报错」, 怎么做「失败 → 停」, 他要什么
// 「换到一半出事的，靠再贴一次安装那一行接上」. The steps test walks the steps itself; this is
// the words' own way through them. Oracle: each installed file and the
// record in turn can be neither replaced nor removed (pin), so that whatever
// the order, a word fails with others already changed: io_failed. Let go, the line pasted next
// puts its release in place, and an uninstall leaves the home as it was. On
// macOS and Windows only: an ordinary user of Linux can pin no file.
func TestAWordThatFailsHalfWayIsRescuedByTheNextLine(t *testing.T) {
	for name, word := range words {
		for stuck, place := range map[string]func(Config) string{
			"the root":      func(c Config) string { return c.Places.Root.Path },
			"the installer": func(c Config) string { return c.Places.Installer.Path },
			"the manifest":  func(c Config) string { return c.Places.Installer.Manifest },
			"the record":    func(c Config) string { return c.Places.Receipt },
		} {
			for line, paste := range lines {
				t.Run(name+" stuck at "+stuck+", then "+line, func(t *testing.T) {
					dir := t.TempDir()
					c := homeIn(t, dir)
					before := tree(t, dir)
					put(t, c, releaseOf("A"))
					unpin := pin(t, place(c))
					outcome, err := word(c, releaseOf("B"))
					var e *program.Error
					if !errors.As(err, &e) || e.Code != "io_failed" {
						t.Errorf("got %q, %v; want io_failed", outcome, err)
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
