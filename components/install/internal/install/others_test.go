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

	"github.com/mingosx/mingos/shared/cli"
)

// strangers are what may be at the command's place and is not mingos, each
// put at path.
var strangers = map[string]func(t *testing.T, path string){
	"a script": func(t *testing.T, path string) { write(t, path, "#!/bin/sh\necho mingos\n") },
	"another Go program": func(t *testing.T, path string) {
		write(t, path, string(goProgram("example.com/other/cmd/mingos", "A")))
	},
	"another program of this module": func(t *testing.T, path string) {
		write(t, path, string(goProgram("github.com/mingosx/mingos/components/install/cmd/mingos-install", "A")))
	},
	"mingos cut short": func(t *testing.T, path string) {
		root := string(goProgram(rootPackage, "A"))
		write(t, path, root[:len(root)/2])
	},
	"a directory": func(t *testing.T, path string) {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	},
	"a link to mingos": func(t *testing.T, path string) {
		elsewhere := filepath.Join(t.TempDir(), "mingos")
		write(t, elsewhere, string(goProgram(rootPackage, "A")))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.Symlink(elsewhere, path)); err != nil {
			t.Fatal(err)
		}
	},
}

// withAStranger runs test in a home that has each of the strangers at the
// command's place, nothing else of mingos in it and an installed A around it.
// start is the home before either came.
func withAStranger(t *testing.T, test func(t *testing.T, c Config, dir string, start map[string]entry)) {
	for name, puts := range strangers {
		if runtime.GOOS == "windows" && name == "a link to mingos" {
			continue // making a link takes a right of its own there
		}
		for home, installed := range map[string]bool{"in an empty home": false, "over an install": true} {
			t.Run(name+" "+home, func(t *testing.T) {
				dir := t.TempDir()
				c := homeIn(t, dir)
				start := tree(t, dir)
				if installed {
					put(t, c, releaseOf("A"))
					if err := os.Remove(c.command()); err != nil {
						t.Fatal(err)
					}
				}
				puts(t, c.command())
				test(t, c, dir, start)
			})
		}
	}
}

// refusesTheCommand checks that err says that what is at the command's place
// is not mingos's, and where that is.
func refusesTheCommand(t *testing.T, c Config, outcome Outcome, err error) {
	t.Helper()
	var e *cli.Error
	if !errors.As(err, &e) || e.Code != "target_not_ours" {
		t.Errorf("got %q, %v; want target_not_ours", outcome, err)
		return
	}
	details, _ := json.Marshal(e.Details) // as the caller gets them
	var named struct{ Path string }
	if _ = json.Unmarshal(details, &named); named.Path != c.command() {
		t.Errorf("details %s; want them to name %s", details, c.command())
	}
}

// Somebody else's program in the command's place must not be written over.
// Oracle: the code and the place it names; the home as it was.
func TestWhatIsNotMingosAtTheCommandsPlaceStopsAnInstall(t *testing.T) {
	withAStranger(t, func(t *testing.T, c Config, dir string, _ map[string]entry) {
		before := tree(t, dir)
		outcome, err := words["install"](c, releaseOf("B"))
		refusesTheCommand(t, c, outcome, err)
		sameTree(t, before, tree(t, dir))
	})
}

// Somebody else's program in the command's place must survive an uninstall, and
// the uninstall must not end as if the command were gone.
func TestAnUninstallLeavesWhatIsNotMingosAtTheCommandsPlaceAndSaysSo(t *testing.T) {
	withAStranger(t, func(t *testing.T, c Config, dir string, start map[string]entry) {
		kept := filepath.Join(c.own(), "note", "notes.jsonl")
		write(t, kept, "its owner's")
		before := tree(t, dir)
		outcome, err := words["uninstall"](c, releaseOf("B"))
		refusesTheCommand(t, c, outcome, err)
		// He keeps that program, and sees this each time: it has to say that
		// mingos is gone all the same, and what stays of it, to a program too.
		var e *cli.Error
		if errors.As(err, &e) && (!strings.Contains(e.Message, "mingos itself is gone") || !strings.Contains(e.Message, c.own())) {
			t.Errorf("%q; want it to say that mingos is gone, and to name %s, which stays", e.Message, c.own())
		}
		said, _ := json.Marshal(e)
		var stays struct {
			Details struct {
				KeptDirs []string `json:"kept_dirs"`
				PathHint string   `json:"path_hint"`
			}
		}
		if _ = json.Unmarshal(said, &stays); !slices.Contains(stays.Details.KeptDirs, c.own()) || (stays.Details.PathHint != "") != (c.onPath(t) > 0) {
			t.Errorf("%s; want kept_dirs to name %s, and path_hint to tell of a line that stays", said, c.own())
		}
		for p := kept; p != dir; p = filepath.Dir(p) {
			start[p] = before[p]
		}
		for p := c.command(); p != dir; p = filepath.Dir(p) {
			start[p] = before[p]
		}
		if p := filepath.Join(dir, startUpFile); runtime.GOOS != "windows" { // the directory is not empty: its line stays
			start[p] = before[p]
		}
		sameTree(t, start, tree(t, dir))
	})
}

// A command changed after it was installed, but mingos still, must not lock its
// owner out of updating and uninstalling.
func TestACommandThatIsStillMingosIsReplacedAndRemoved(t *testing.T) {
	for line, paste := range lines {
		t.Run(line, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			before := tree(t, dir)
			put(t, c, releaseOf("B"))
			write(t, c.command(), string(goProgram(rootPackage, "B"))+"changed")
			paste(t, c)
			if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
				t.Errorf("uninstall: %q, %v; want %q", r.Outcome, err, Uninstalled)
			}
			sameTree(t, before, tree(t, dir))
		})
	}
}

// What a user or a later component keeps in ~/.mingos must survive an update and
// an uninstall, and the uninstall must say where it is.
func TestAnUninstallLeavesOthersFilesInItsDirectories(t *testing.T) {
	dir := t.TempDir()
	c := homeIn(t, dir)
	want := tree(t, dir)
	put(t, c, releaseOf("A"))
	beside := filepath.Dir(c.manifest())
	theirs := []string{filepath.Join(beside, "later.json"), filepath.Join(c.own(), "note", "notes.jsonl")}
	for _, p := range theirs {
		write(t, p, "someone else's")
	}
	before := tree(t, dir)
	put(t, c, releaseOf("B"))
	r, err := Uninstall(c)
	if err != nil || r.Outcome != Uninstalled {
		t.Errorf("got %q, %v; want %q", r.Outcome, err, Uninstalled)
	}
	printed, _ := json.Marshal(r) // as the caller gets it
	var said struct {
		KeptDirs []string `json:"kept_dirs"`
	}
	if err := json.Unmarshal(printed, &said); err != nil || !slices.Contains(said.KeptDirs, beside) || !slices.Contains(said.KeptDirs, c.own()) {
		t.Errorf("%s (%v); want kept_dirs to list %s and %s", printed, err, beside, c.own())
	}
	for _, p := range theirs {
		for ; strings.HasPrefix(p, c.own()); p = filepath.Dir(p) {
			want[p] = before[p]
		}
	}
	sameTree(t, want, tree(t, dir))
}

// Somebody who keeps ~/.mingos on another disk by a link must find the link and
// what it leads to as they were.
func TestALinkInTheDirectorysPlaceStays(t *testing.T) {
	if runtime.GOOS == "windows" {
		return // making a link takes a right of its own there
	}
	for name, file := range map[string]string{"with a file in it": "notes.txt", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			dir, elsewhere := t.TempDir(), t.TempDir()
			c := homeIn(t, dir)
			if file != "" {
				write(t, filepath.Join(elsewhere, file), "its owner's")
			}
			if err := os.Symlink(elsewhere, filepath.Join(dir, ".mingos")); err != nil {
				t.Fatal(err)
			}
			home, there := tree(t, dir), tree(t, elsewhere)
			put(t, c, releaseOf("A"))
			if _, err := os.Stat(filepath.Join(elsewhere, "bin", "install.json")); err != nil {
				t.Errorf("control: the install did not go through the link: %v", err)
			}
			if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
				t.Errorf("got %q, %v; want %q", r.Outcome, err, Uninstalled)
			}
			sameTree(t, home, tree(t, dir))
			sameTree(t, there, tree(t, elsewhere))
		})
	}
}
