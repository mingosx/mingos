package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/components/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

func (c Config) install(rel release.Release) (Result, error) {
	s, err := c.of(rel.Commit).Selection()
	if err != nil {
		return Result{}, err
	}
	return s.Install(rel, func([]layout.Program) error { return nil })
}

func put(t *testing.T, c Config, rel release.Release) Result {
	t.Helper()
	r, err := c.install(rel)
	if err != nil {
		t.Fatal(err)
	}
	holdsAll(t, c, rel)
	return r
}

func holdsAll(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	for _, p := range c.Places.Programs {
		holds(t, p.Path, rel.Files[p.Name])
		if p.Manifest == "" {
			continue
		}
		data, err := os.ReadFile(p.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		m, bad := contract.Decode(data)
		if bad != nil || m.Program != p.Path || len(m.Words) != 1 || m.Words[0].Name != strings.TrimPrefix(p.Name, "mingos-") || m.Words[0].Description != wordOf(rel.Commit) {
			t.Fatalf("the manifest %s (%v); want %s and the word of %s", data, bad, p.Path, rel.Commit)
		}
	}
}

func holds(t *testing.T, path string, want []byte) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s holds %.80q (%v); want %.80q", path, got, err, want)
	}
}

var words = map[string]func(Config, release.Release) (Outcome, error){
	"install": func(c Config, rel release.Release) (Outcome, error) {
		r, err := c.install(rel)
		return r.Outcome, err
	},
	"uninstall": func(c Config, _ release.Release) (Outcome, error) {
		r, err := Uninstall(c)
		return r.Outcome, err
	},
}

// A program that runs while it is updated must not have its file written over
// under it. A second name for each file stands for the process that holds it.
func TestAnUpdateDoesNotWriteIntoTheOldPrograms(t *testing.T) {
	c := homeIn(t, t.TempDir())
	a := releaseOf("A")
	put(t, c, a)
	aside := t.TempDir()
	old := map[string][]byte{c.command(): a.Files["mingos"], c.installer(): a.Files["mingos-install"]}
	for path := range old {
		if err := os.Link(path, filepath.Join(aside, filepath.Base(path))); err != nil {
			t.Fatal(err)
		}
	}
	put(t, c, releaseOf("B"))
	for path, data := range old {
		holds(t, filepath.Join(aside, filepath.Base(path)), data)
	}
}

// Whoever pastes the line again over the same release must lose nothing by it.
// Files only their owner may run, as a umask of 077 leaves them, lost nothing.
func TestTheSameReleaseAgainWritesNothing(t *testing.T) {
	for name, then := range map[string]func(t *testing.T, path string){
		"just installed": func(*testing.T, string) {},
		"its owner's alone": func(t *testing.T, path string) {
			info, err := os.Stat(path)
			if err == nil {
				err = os.Chmod(path, info.Mode()&0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		"beside what a stopped run left": func(t *testing.T, path string) {
			write(t, layout.TempName(path), "half a fi")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			put(t, c, releaseOf("A"))
			for _, path := range c.files() {
				then(t, path)
			}
			before := tree(t, dir)
			if got := put(t, c, releaseOf("A")).Outcome; got != AlreadyInstalled {
				t.Errorf("got %q; want %q", got, AlreadyInstalled)
			}
			after := tree(t, dir)
			sameTree(t, before, after)
			for p, was := range before {
				if is, there := after[p]; there && (!os.SameFile(was.info, is.info) || !was.info.ModTime().Equal(is.info.ModTime())) {
					t.Errorf("%s was written", p)
				}
			}
		})
	}
}

// Whatever of mingos is gone or broken, the line pasted next must put it right,
// and an uninstall must take the rest away.
func TestWhatIsBrokenOrGoneIsPutRightByTheNextLine(t *testing.T) {
	half := func(path string) error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		return os.Truncate(path, info.Size()/2)
	}
	for name, harm := range map[string]func(Config) error{
		"everything but the command gone": func(c Config) error {
			return os.RemoveAll(c.own())
		},
		"the installer cut short": func(c Config) error { return half(c.installer()) },
		"the manifest cut short":  func(c Config) error { return half(c.manifest()) },
		"the manifest of a home moved here since, naming its old place": func(c Config) error {
			data, err := os.ReadFile(c.manifest())
			return errors.Join(err, os.WriteFile(c.manifest(), bytes.Replace(data, []byte(".mingos"), []byte("old"), 1), 0o644))
		},
		"the command changed but still mingos": func(c Config) error {
			return os.WriteFile(c.command(), append(goProgram(rootPackage, "B"), "changed"...), 0o755)
		},
		"the installer gone": func(c Config) error { return os.Remove(c.installer()) },
		"the manifest gone":  func(c Config) error { return os.Remove(c.manifest()) },
		"the command gone":   func(c Config) error { return os.Remove(c.command()) },
	} {
		for line, paste := range lines {
			t.Run(name+", then "+line, func(t *testing.T) {
				dir := t.TempDir()
				c := homeIn(t, dir)
				before := tree(t, dir)
				put(t, c, releaseOf("B"))
				if err := harm(c); err != nil {
					t.Fatal(err)
				}
				paste(t, c)
				if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
					t.Errorf("uninstall: %q, %v; want %q", r.Outcome, err, Uninstalled)
				}
				sameTree(t, before, tree(t, dir))
			})
		}
	}
}

// Nobody may be told that mingos was not there while one of its files was.
func TestAnUninstallSaysWhetherAnythingWasInstalled(t *testing.T) {
	for _, r := range []struct {
		name string
		left func(Config) []string // of an install, before the uninstall
		want Outcome
	}{
		{"the command alone", func(c Config) []string { return []string{c.command()} }, Uninstalled},
		{"the installer alone", func(c Config) []string { return []string{c.installer()} }, Uninstalled},
		{"the manifest alone", func(c Config) []string { return []string{c.manifest()} }, Uninstalled},
		{"a stopped run's files and empty directories", func(Config) []string { return nil }, AlreadyUninstalled},
	} {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			before := tree(t, dir)
			put(t, c, releaseOf("A"))
			left := r.left(c)
			for _, path := range c.files() {
				if len(left) == 0 || left[0] != path {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				if len(left) == 0 {
					write(t, layout.TempName(path), "half a fi")
				}
			}
			for _, want := range []Outcome{r.want, AlreadyUninstalled} { // and once more, with nothing there
				if got, err := Uninstall(c); err != nil || got.Outcome != want {
					t.Errorf("got %q, %v; want %q", got.Outcome, err, want)
				}
				sameTree(t, before, tree(t, dir))
			}
		})
	}
}

// ~/.local/bin is every program's: empty after an uninstall, it stays.
func TestAnUninstallLeavesTheDirectoriesEveryProgramShares(t *testing.T) {
	dir := t.TempDir()
	c := startUp(t, dir, configOf(t, dir))
	put(t, c, releaseOf("A"))
	if _, err := Uninstall(c); err != nil {
		t.Fatal(err)
	}
	onlyShared(t, dir)
}

// Adding components must neither strand an earlier one on an older release nor install any unasked for.
func TestAnInstallUpdatesRegisteredComponentsAndAddsOnlyTheChosenOnes(t *testing.T) {
	base := homeIn(t, t.TempDir())
	c := choose(base, "blue", "red", "green", "gold")
	for _, step := range []struct {
		commit, selection string
		want              []string
	}{
		{"A", "blue", []string{"blue"}},
		{"B", "red,gold", []string{"blue", "red", "gold"}},
		{"bare", "", []string{"blue", "red", "gold"}},
		{"C", "all", []string{"blue", "red", "green", "gold"}},
	} {
		if step.selection == "" {
			write(t, c.program("mingos-blue").Manifest, "{")
		}
		c.Components = step.selection
		rel := releaseOf(step.commit)
		if _, err := c.install(rel); err != nil {
			t.Fatal(err)
		}
		want := choose(base, step.want...)
		holdsAll(t, want, rel)
		files := want.files()
		for _, path := range c.files() {
			if slices.Contains(files, path) {
				continue
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Errorf("%s: unasked for %s: %v", step.selection, path, err)
			}
		}
	}
}

// A mistake in one name must not silently install the other components.
func TestAnInvalidSelectionInstallsNothing(t *testing.T) {
	for _, selection := range []string{"blue,unknown", "blue,", "all,blue"} {
		dir := t.TempDir()
		c := choose(homeIn(t, dir), "blue")
		before := tree(t, dir)
		c.Components = selection
		_, err := c.install(releaseOf("A"))
		if e, ok := errors.AsType[*cli.Error](err); !ok || e.Code != "usage" {
			t.Errorf("%q: got %v; want usage", c.Components, err)
		}
		sameTree(t, before, tree(t, dir))
	}
}

// Removing one optional component must take its program and manifest alone: the
// other programs, every component's data and the PATH entry stay, the
// directories named are the data of what was asked for, and the installed
// installer, which stays, can do it on Windows too.
func TestRemovingAComponentTakesItsProgramAndManifestAlone(t *testing.T) {
	dir := t.TempDir()
	c := choose(homeIn(t, dir), "blue", "red")
	c.Components = "blue,red"
	put(t, c, releaseOf("A"))
	c.Program = c.installer() // the installed one is what runs this
	blue, red := filepath.Join(c.own(), "blue"), filepath.Join(c.own(), "red")
	for _, data := range []string{blue, red} {
		write(t, filepath.Join(data, "list.jsonl"), "its owner's")
	}
	for _, step := range []struct {
		selection, gone string
		kept            []string
	}{
		{"blue", "mingos-blue", []string{blue}},
		{"all", "mingos-red", []string{blue, red}},
	} {
		want := tree(t, dir)
		for _, path := range c.program(step.gone).Files() {
			delete(want, path)
		}
		c.Components = step.selection
		r, err := Uninstall(c)
		if err != nil || r.Outcome != Uninstalled || !slices.Equal(slices.Sorted(slices.Values(r.KeptDirs)), step.kept) {
			t.Errorf("%s: %q, %q, %v; want %q and %q", step.selection, r.Outcome, r.KeptDirs, err, Uninstalled, step.kept)
		}
		sameTree(t, want, tree(t, dir))
		if n := c.onPath(t); n != 1 {
			t.Errorf("%s: the command's directory is %d times on the user's PATH; want once", step.selection, n)
		}
	}
}
