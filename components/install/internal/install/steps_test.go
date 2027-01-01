package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
)

// job is one way a home changes: the word that does it, what that word
// answers once it is done, the release whose files are there together, and its
// steps, the home brought to where it begins.
type job struct {
	word    string
	done    Outcome
	release string
	extra   string
	steps   func(*testing.T, Config) []func() error
}

var jobs = map[string]job{
	"a first install": {"install", AlreadyInstalled, "B", "", func(t *testing.T, c Config) []func() error {
		return installSteps(t, c, "B")
	}},
	"an update": {"install", AlreadyInstalled, "B", "blue", func(t *testing.T, c Config) []func() error {
		return installSteps(t, c, "B")
	}},
	"an uninstall": {"uninstall", AlreadyUninstalled, "A", "", func(t *testing.T, c Config) []func() error {
		put(t, c, releaseOf("A"))
		return new(UninstallResult).removal(c)
	}},
}

func installSteps(t *testing.T, c Config, commit string) []func() error {
	t.Helper()
	s, err := look(c.of(commit), releaseOf(commit))
	if err != nil {
		t.Fatal(err)
	}
	return s.steps(c.of(commit))
}

// lines are what may be pasted next, before the uninstall that ends it all.
var lines = map[string]func(*testing.T, Config){
	"an uninstall":     func(*testing.T, Config) {},
	"the same release": func(t *testing.T, c Config) { put(t, c, releaseOf("B")) },
	"another release":  func(t *testing.T, c Config) { put(t, c, releaseOf("C")) },
}

// A machine that goes down in the middle of a job must be put right by the line
// pasted next, wherever the job was: each one is stopped after each of its steps,
// and once more with the file that step wrote cut short. No step may change more
// than one file: that would hide a place to stop. Stopped anywhere, no manifest is
// broken, and the command is there only with the rest of its release.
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
	if j.extra != "" {
		c = choose(c, j.extra)
		c.Components = j.extra
		put(t, c, releaseOf("A"))
		c.Components = ""
	}
	steps := j.steps(t, c)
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
	if j.extra != "" {
		if _, err := os.Stat(c.program("mingos-" + j.extra).Manifest); err != nil {
			t.Errorf("a bare update would forget %s: %v", j.extra, err)
		}
	}
	if root, _ := os.ReadFile(c.command()); bytes.Equal(root, releaseOf(j.release).Files["mingos"]) {
		holdsAll(t, c, releaseOf(j.release))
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
	dir := filepath.Dir(c.manifest())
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
