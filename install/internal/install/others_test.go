package install

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
		t.Fatal(err)
	}
}

// Intent 2026-12-26 干净的开局 测什么「别人的文件」:「目标位置有别人的文件或链接 → 拒绝、不动」; intent「另一张清单已认领
// `install` → 拒绝、什么都不写」. Oracle: the code and what its details name,
// by hand; the home as it was, but for the lock.
func TestWhatIsSomeoneElsesStopsAnInstall(t *testing.T) {
	for _, r := range []struct {
		name, code string
		put        func(t *testing.T, c Config) (named string) // what the details name
	}{
		{"a file at the root's place", "target_not_ours", func(t *testing.T, c Config) string {
			write(t, c.Places.Root.Path, "someone else's")
			return c.Places.Root.Path
		}},
		{"a file at the manifest's place", "target_not_ours", func(t *testing.T, c Config) string {
			write(t, c.Places.Installer.Manifest, "{}")
			return c.Places.Installer.Manifest
		}},
		{"the installed root replaced", "target_not_ours", func(t *testing.T, c Config) string {
			put(t, c, releaseOf("A"))
			write(t, c.Places.Root.Path, "someone else's")
			return c.Places.Root.Path
		}},
		{"the installed root moved, a link to it in its place", "target_not_ours", func(t *testing.T, c Config) string {
			put(t, c, releaseOf("A"))
			moved := filepath.Join(t.TempDir(), "mingos")
			if err := os.Rename(c.Places.Root.Path, moved); err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS == "windows" { // making a link takes a right of its own there
				write(t, c.Places.Root.Path, "someone else's")
			} else if err := os.Symlink(moved, c.Places.Root.Path); err != nil {
				t.Fatal(err)
			}
			return c.Places.Root.Path
		}},
		{"its word claimed by another component", "word_claimed", func(t *testing.T, c Config) string {
			rival, err := json.Marshal(contract.Manifest{MinReaderVersion: 1, MinWriterVersion: 1,
				Program: filepath.Join(t.TempDir(), "rival.exe"), Words: []contract.Word{{Name: "install"}}})
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(filepath.Dir(c.Places.Installer.Manifest), "rival.json"), string(rival))
			return "rival"
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			named := r.put(t, c)
			before := tree(t, dir)
			outcome, err := words["install"](c, releaseOf("B"))
			var e *cli.Error
			if !errors.As(err, &e) || e.Code != r.code {
				t.Fatalf("got %q, %v; want %s", outcome, err, r.code)
			}
			details, _ := json.Marshal(e.Details)
			var d struct{ Path, Component string }
			if _ = json.Unmarshal(details, &d); d.Path+d.Component != named {
				t.Errorf("details %s; want them to name %s", details, named)
			}
			after := tree(t, dir)
			for _, s := range []map[string]entry{before, after} {
				delete(s, c.Places.Lock)
				delete(s, filepath.Dir(c.Places.Lock))
			}
			sameTree(t, before, after)
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「别人的文件」:「被改过的文件、目录里别人的文件 → 卸载留下并报出」. Oracle: an
// installed home whose root was changed, with a file of someone else's in a
// directory the installer made: both are there afterwards, said to be, and of
// the installer's own nothing but the directories that hold them.
func TestAnUninstallLeavesAndReportsWhatIsNotItsOwn(t *testing.T) {
	dir := t.TempDir()
	c := homeIn(t, dir)
	before := tree(t, dir)
	put(t, c, releaseOf("A"))
	later := filepath.Join(filepath.Dir(c.Places.Installer.Manifest), "later.json")
	write(t, c.Places.Root.Path, "changed")
	write(t, later, "someone else's")
	r, err := Uninstall(c)
	if err != nil || r.Outcome != Uninstalled {
		t.Fatalf("got %q, %v", r.Outcome, err)
	}
	if len(r.Kept) != 1 || r.Kept[0].Path != c.Places.Root.Path || !slices.Contains(r.KeptDirs, filepath.Dir(later)) {
		t.Errorf("kept %+v, directories %q; want %s and the directory of %s", r.Kept, r.KeptDirs, c.Places.Root.Path, later)
	}
	holds(t, c.Places.Root.Path, []byte("changed"))
	holds(t, later, []byte("someone else's"))
	for p := range tree(t, dir) {
		if _, was := before[p]; !was && !strings.HasPrefix(c.Places.Root.Path, p) && !strings.HasPrefix(later, p) {
			t.Errorf("%s is left", p)
		}
	}
}

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「等锁时家里被卸空，等的那个照样装成」. Oracle: an
// install that waits for the lock on an installed home; whoever holds the
// lock takes everything away meanwhile, the lock too, as an uninstall does.
// The install then puts everything in place.
func TestAnInstallThatWaitedOutAnUninstallInstalls(t *testing.T) {
	c := homeIn(t, t.TempDir())
	put(t, c, releaseOf("A"))
	synctest.Test(t, func(t *testing.T) {
		held, err := lock.Acquire(c.Places.Lock, 0)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		defer func() { <-done }() // whatever the install does
		go func() {
			defer close(done)
			time.Sleep(time.Millisecond) // the install waits by then
			r := new(UninstallResult)
			if err := errors.Join(r.uninstall(c), r.removeLock(held, c.Places.Lock)); err != nil {
				t.Error(err)
			}
			held.Release()
		}()
		put(t, c, releaseOf("B"))
	})
	if _, found, err := c.record(); !found || err != nil {
		t.Errorf("no record of it: %v", err)
	}
}
