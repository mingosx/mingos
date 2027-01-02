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

// A word that really fails half way must say so, and the next line must put it
// right. Each installed file in turn is pinned: neither replaced nor removed. On
// macOS and Windows only: an ordinary user of Linux can pin no file.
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
	for _, p := range c.files() {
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

// A component in use must be told with the same command to run again, never the
// line that removes all of mingos, and that command must finish the job though
// the manifest is already gone.
func TestRemovingAComponentThatSticksIsFinishedByTheSameCommand(t *testing.T) {
	dir := t.TempDir()
	c := choose(homeIn(t, dir), "blue")
	c.Components = "blue"
	put(t, c, releaseOf("A"))
	p := c.program("mingos-blue")
	want := tree(t, dir)
	for _, path := range p.Files() {
		delete(want, path)
	}
	unpin := pin(t, p.Path)
	_, err := Uninstall(c)
	e, ok := errors.AsType[*cli.Error](err)
	if !ok || e.Code != "not_removed" || !strings.Contains(e.Hint, "same command") && !strings.Contains(e.Hint, "mingos uninstall --components blue") ||
		strings.Contains(e.Message+e.Hint, cli.UninstallLine) || strings.Contains(e.Message+e.Hint, "rest of mingos") {
		t.Errorf("got %+v; want not_removed that says to run the same command and nothing of the rest of mingos", e)
	}
	unpin()
	if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
		t.Errorf("again: %q, %v; want %q", r.Outcome, err, Uninstalled)
	}
	sameTree(t, want, tree(t, dir))
}

// A program still open during an uninstall must not bring its word back on the next install.
func TestAProgramLeftWithoutItsManifestIsNotReinstalled(t *testing.T) {
	c := choose(homeIn(t, t.TempDir()), "blue")
	c.Components = "blue"
	put(t, c, releaseOf("A"))
	c.Components = "" // all of mingos goes
	p := c.program("mingos-blue")
	unpin := pin(t, p.Path)
	_, err := Uninstall(c)
	if e, ok := errors.AsType[*cli.Error](err); !ok || e.Code != "not_removed" {
		t.Fatalf("got %v; want not_removed", err)
	}
	onlyLeft(t, c, p.Path, err)
	unpin()
	if _, err := c.install(releaseOf("B")); err != nil {
		t.Fatal(err)
	}
	holds(t, c.command(), releaseOf("B").Files["mingos"])
	if _, err := os.Lstat(p.Manifest); !os.IsNotExist(err) {
		t.Errorf("manifest returned: %s (%v)", p.Manifest, err)
	}
}
