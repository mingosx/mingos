package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/root/contract"
)

// job is one way a home changes: the word that does it, what that word
// answers once it is done, the release whose files are there together, and its
// steps, the home brought to where it begins, with what a kill does to the
// process that takes them.
type job struct {
	word    string
	done    Outcome
	release string
	steps   func(*testing.T, Config) (steps []func() error, kill func())
}

var jobs = map[string]job{
	"a first install": {"install", AlreadyInstalled, "B", func(t *testing.T, c Config) ([]func() error, func()) {
		return installSteps(t, c, "B")
	}},
	"an update": {"install", AlreadyInstalled, "B", func(t *testing.T, c Config) ([]func() error, func()) {
		put(t, c, releaseOf("A"))
		return installSteps(t, c, "B")
	}},
	"an uninstall": {"uninstall", AlreadyUninstalled, "A", func(t *testing.T, c Config) ([]func() error, func()) {
		put(t, c, releaseOf("A"))
		held, err := lock.Acquire(c.Places.Lock, 0)
		if err != nil {
			t.Fatal(err)
		}
		return new(UninstallResult).removal(c, held), held.Release
	}},
}

// installSteps are the steps of an install of the release commit, which is
// killed with nothing but its lock file left behind.
func installSteps(t *testing.T, c Config, commit string) ([]func() error, func()) {
	t.Helper()
	held, err := lock.Acquire(c.Places.Lock, 0)
	if err != nil {
		t.Fatal(err)
	}
	s, err := look(c.of(commit), releaseOf(commit))
	if err != nil {
		t.Fatal(err)
	}
	return s.steps(c.of(commit)), held.Release
}

// lines are what may be pasted next, before the uninstall that ends it all.
var lines = map[string]func(*testing.T, Config){
	"an uninstall":     func(*testing.T, Config) {},
	"the same release": func(t *testing.T, c Config) { put(t, c, releaseOf("B")) },
	"another release":  func(t *testing.T, c Config) { put(t, c, releaseOf("C")) },
}

// Intent 2026-12-27 搬进一个文件夹 测什么「再贴一次那一行救得回」:「首装、更新停在任一步，写出的文件完整或截短 → 盘上没有写了
// 一半的登记；再装同版、再装另一版都成」「首装、更新、卸载停在任一步 → 直接卸，自己的一个不剩」; 怎么做「命令最后换上」
// 「倒着来，命令最先」「锁，空文件，卸载最后删」.
// Oracle: each job stopped after each of its steps, nothing taken back; and
// once more with the file that step wrote, whatever its name, cut short. No
// step is seen to change more than one file, which would hide another place
// to stop. No manifest is broken then, the command is there only with the
// rest of its release, and none of the three files without the lock; the line
// pasted next puts its release in place; and an uninstall leaves the home as
// it was before the job. After its last step the job is done: its word says
// so. The line that puts the command on the user's PATH is one of the steps
// (intent 2026-12-27 贴一行就真装上 测什么「已装好也照样走到它」): after an install it
// is there once, however far the job before had come, and after an uninstall
// not at all.
func TestAJobStoppedAfterAnyStepIsRescuedByTheNextLine(t *testing.T) {
	for name, job := range jobs {
		for line := range lines {
			t.Run(name+", then "+line, func(t *testing.T) {
				t.Parallel()
				for n, all := 0, 0; n <= all; n++ {
					var wrote bool
					if all, wrote = job.stopped(t, n, false, line); wrote {
						job.stopped(t, n, true, line)
					}
				}
			})
		}
	}
}

// stopped stops the job after n steps, what the last one wrote cut short
// when cut, and has the line pasted next rescue it. It returns how many steps the job has,
// and whether the last one taken wrote a file.
func (j job) stopped(t *testing.T, n int, cut bool, line string) (all int, wrote bool) {
	defer func() {
		if t.Failed() {
			t.Fatalf("stopped after step %d of %d, what it wrote cut short: %v", n, all, cut)
		}
	}()
	dir := t.TempDir()
	c := homeIn(t, dir)
	before := tree(t, dir)
	steps, kill := j.steps(t, c)
	defer kill()
	all = len(steps)
	file := ""
	for i, step := range steps[:n] {
		var was map[string]entry
		if i == n-1 { // the steps before it were the last ones of earlier stops
			was = tree(t, dir)
		}
		if err := step(); err != nil {
			t.Fatal(err)
		}
		if i == n-1 {
			file = oneChange(t, was, tree(t, dir))
		}
	}
	kill()
	if cut {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(file, info.Size()/2); err != nil {
			t.Fatal(err)
		}
	}
	noBrokenManifest(t, c)
	if root, _ := os.ReadFile(c.Places.Root.Path); bytes.Equal(root, releaseOf(j.release).Files["mingos"]) {
		holdsAll(t, c, releaseOf(j.release))
	}
	if _, err := os.Lstat(c.Places.Lock); err != nil {
		for _, path := range c.files() {
			if _, err := os.Lstat(path); err == nil {
				t.Errorf("the lock is gone, and %s is there", path)
			}
		}
	}
	if n == all {
		if got, err := words[j.word](c, releaseOf("B")); got != j.done {
			t.Errorf("every step taken, %s says %q, %v; want %q", j.word, got, err, j.done)
		}
	}
	lines[line](t, c)
	if n := c.onPath(t); n != 1 && line != "an uninstall" {
		t.Errorf("after the install the command's directory is %d times on the user's PATH; want once", n)
	}
	if _, err := Uninstall(c); err != nil {
		t.Fatal(err)
	}
	sameTree(t, before, tree(t, dir))
	if n := c.onPath(t); n != 0 {
		t.Errorf("after the uninstall the command's directory is still %d times on the user's PATH", n)
	}
	return all, file != "" && filepath.Base(file) != startUpFile // an install adds its line in one short write, which nothing cuts
}

// oneChange fails the test when a step that led from was to is changed more
// than one file — written, made, removed or renamed — and returns the file it
// wrote, "" when it wrote none. Directories do not count: an empty one more
// or less is all a stop between two of them leaves.
func oneChange(t *testing.T, was, is map[string]entry) (wrote string) {
	t.Helper()
	var gone, changed []string
	for p, e := range was {
		if _, there := is[p]; !there && !e.info.IsDir() {
			gone = append(gone, p)
		}
	}
	for p, e := range is {
		if old, there := was[p]; !e.info.IsDir() && (!there || !old.same(e)) {
			changed = append(changed, p)
		}
	}
	for _, p := range changed { // an install that writes it all anew is seen in startup_unix_test.go
		if old := was[p]; filepath.Base(p) == startUpFile && old.info != nil && os.SameFile(old.info, is[p].info) && !strings.HasPrefix(is[p].content, old.content) {
			t.Errorf("%s was written over where it lies: a stop half way loses what its owner wrote", p)
		}
	}
	renamed := len(gone) == 1 && len(changed) == 1 && os.SameFile(was[gone[0]].info, is[changed[0]].info)
	if len(gone)+len(changed) > 1 && !renamed {
		t.Errorf("one step changed more than one file, so a stop within it is not seen here: gone %q, new or changed %q", gone, changed)
	}
	if len(gone) == 0 && len(changed) == 1 {
		return changed[0]
	}
	return ""
}

// noBrokenManifest reads the components directory as the root does.
func noBrokenManifest(t *testing.T, c Config) {
	t.Helper()
	dir := filepath.Dir(c.Places.Installer.Manifest)
	entries, _ := os.ReadDir(dir) // none yet: no manifest either
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if _, bad := contract.Decode(data); err != nil || bad != nil {
			t.Errorf("the manifest %s is broken: %v, %v", e.Name(), err, bad)
		}
	}
}
