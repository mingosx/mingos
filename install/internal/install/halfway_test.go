//go:build darwin || windows

package install

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「再贴一次那一行救得回」:「装与卸真的半路失败 → 报错、不退 0，松开后再贴、再卸都
// 成」. The steps test walks the steps itself; this is the words' own way
// through them. Oracle: each installed file in turn can be neither replaced
// nor removed (pin), so that a word fails there, whatever it did before: an
// install with io_failed; an uninstall with not_removed, that file named with
// what the system says of it, which it says to this test too, and all the rest
// of mingos gone. Let go, the line pasted next puts its release in place, and an
// uninstall leaves the home as it was. On macOS and Windows only: an ordinary
// user of Linux can pin no file.
func TestAWordThatFailsHalfWayIsRescuedByTheNextLine(t *testing.T) {
	for name, word := range words {
		for stuck, place := range map[string]func(Config) string{
			"the root":      func(c Config) string { return c.command() },
			"the installer": func(c Config) string { return c.installer() },
			"the manifest":  func(c Config) string { return c.manifest() },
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
					want := map[string]string{"install": "io_failed", "uninstall": "not_removed"}[name]
					if !errors.As(err, &e) || e.Code != want {
						t.Errorf("got %q, %v; want %s", outcome, err, want)
					}
					if name == "uninstall" {
						onlyLeft(t, c, place(c), err)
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

// Whoever uninstalls at a terminal sees the message alone: a file it leaves out
// is one he never learns of. Oracle: two files pinned, both in it.
func TestAnUninstallNamesEveryFileThatStays(t *testing.T) {
	c := homeIn(t, t.TempDir())
	put(t, c, releaseOf("A"))
	pin(t, c.installer())
	pin(t, c.manifest())
	_, err := Uninstall(c)
	var e *cli.Error
	if !errors.As(err, &e) || e.Code != "not_removed" || !strings.Contains(e.Message, c.installer()) || !strings.Contains(e.Message, c.manifest()) {
		t.Errorf("got %v; want not_removed, naming %s and %s", err, c.installer(), c.manifest())
	}
}

// onlyLeft checks that of mingos's files the uninstall that ended with err
// left the one at path alone, and names it.
func onlyLeft(t *testing.T, c Config, path string, err error) {
	t.Helper()
	for _, p := range append(c.files(), c.Places.Lock) {
		if _, lerr := os.Lstat(p); (lerr == nil) != (p == path) {
			t.Errorf("%s: %v; want %s left and no other", p, lerr, path)
		}
	}
	var said *fs.PathError
	if !errors.As(os.Remove(path), &said) {
		t.Fatalf("control: %s can be removed", path)
	}
	var e *cli.Error
	errors.As(err, &e)
	details, _ := json.Marshal(e) // as the caller gets it
	var named struct {
		Details struct {
			Files []struct{ Path, Error string }
		}
	}
	if _ = json.Unmarshal(details, &named); len(named.Details.Files) != 1 || named.Details.Files[0].Path != path ||
		!strings.Contains(named.Details.Files[0].Error, said.Err.Error()) {
		t.Errorf("%s; want details.files to name %s with %q", details, path, said.Err)
	}
}
