package install

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/root/contract"
)

// job is one way a home changes: the word that does it, what that word
// answers once it is done, and its steps, the home brought to where it begins.
type job struct {
	word  string
	done  Outcome
	steps func(*testing.T, Config) []func() error
}

var jobs = map[string]job{
	"a first install": {"install", AlreadyInstalled, func(t *testing.T, c Config) []func() error {
		return installSteps(t, c, "B")
	}},
	"an update": {"install", AlreadyInstalled, func(t *testing.T, c Config) []func() error {
		put(t, c, releaseOf("A"))
		return installSteps(t, c, "B")
	}},
	// Intent 2026-12-26 干净的开局 测什么「多一个程序不必再改格式」:「记录里多一个文件 → 直接卸、再装一次再卸，都卸净」.
	"an update of an install with one program more": {"install", AlreadyInstalled, func(t *testing.T, c Config) []func() error {
		put(t, c, releaseOf("A"))
		more := filepath.Join(filepath.Dir(c.Places.Installer.Path), "mingos-more")
		if err := os.WriteFile(more, []byte("one program more\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		recordAs020(t, c, more)
		return installSteps(t, c, "B")
	}},
	"an uninstall": {"uninstall", AlreadyUninstalled, func(t *testing.T, c Config) []func() error {
		put(t, c, releaseOf("A"))
		record, _, err := c.record()
		if err != nil {
			t.Fatal(err)
		}
		return new(UninstallResult).steps(c, record)
	}},
}

// recordAs020 writes the record of what c has installed as 0.2.0 did, with
// fields this version does not know, and more among the files.
func recordAs020(t *testing.T, c Config, more string) {
	t.Helper()
	now, _, err := c.record()
	if err != nil {
		t.Fatal(err)
	}
	files := []map[string]string{}
	for _, f := range [][2]string{{"installer", c.Places.Installer.Path}, {"manifest", c.Places.Installer.Manifest}, {"root", c.Places.Root.Path}, {"more", more}} {
		data, err := os.ReadFile(f[1])
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, map[string]string{"role": f[0], "path": f[1], "sha256": fingerprint(data)})
	}
	record, err := json.Marshal(map[string]any{"min_reader_version": 1, "min_writer_version": 1, "source": "", "commit": "A",
		"files": files, "dirs": now.Dirs, "pending": nil})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Places.Receipt, record, 0o644); err != nil {
		t.Fatal(err)
	}
}

func installSteps(t *testing.T, c Config, commit string) []func() error {
	held, err := lock.Acquire(c.Places.Lock, 0)
	if err != nil {
		t.Fatal(err)
	}
	held.Release() // let go and its file left, as by a kill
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
	// Stopped where what the first stop left is known from the new record only.
	"another release, stopped once its record is in, and a third": func(t *testing.T, c Config) {
		before, _ := os.ReadFile(c.Places.Receipt) // none yet: ""
		for _, step := range installSteps(t, c, "C") {
			if err := step(); err != nil {
				t.Fatal(err)
			}
			if now, _ := os.ReadFile(c.Places.Receipt); string(now) != string(before) {
				break
			}
		}
		put(t, c, releaseOf("D"))
	},
}

// Intent 2026-12-26 干净的开局 测什么「再贴一次那一行救得回」:「首装、更新停在任一步，临时文件完整或截断 → 再装同版、再装
// 另一版都成」「首装、更新、卸载停在任一步 → 直接卸，自己的文件一个不剩；首装在记下在途之前停的只许剩空目录，写了一
// 半的记录临时文件由卸载清掉」「上面每种状态，组件目录里没有坏登记」.
// Oracle: each job stopped after each of its steps, nothing taken back; and
// once more with the file that step wrote, whatever its name, cut short. No
// step is seen to change more than one thing, which would hide another place
// to stop. No manifest is broken then; the line pasted next puts its release in place;
// and an uninstall leaves the home as it was before the job, but for empty
// directories where a stop left no record. After its last step the job is
// done: its word says so.
func TestAJobStoppedAfterAnyStepIsRescuedByTheNextLine(t *testing.T) {
	for name, job := range jobs {
		for line, paste := range lines {
			t.Run(name+", then "+line, func(t *testing.T) {
				t.Parallel()
				for n, all := 0, 0; n <= all; n++ {
					var wrote bool
					if all, wrote = job.stopped(t, n, false, paste); wrote {
						job.stopped(t, n, true, paste)
					}
				}
			})
		}
	}
}

// stopped stops the job after n steps, what the last one wrote cut short
// when cut, and has paste rescue it. It returns how many steps the job has,
// and whether the last one taken wrote a file.
func (j job) stopped(t *testing.T, n int, cut bool, paste func(*testing.T, Config)) (all int, wrote bool) {
	defer func() {
		if t.Failed() {
			t.Fatalf("stopped after step %d of %d, what it wrote cut short: %v", n, all, cut)
		}
	}()
	dir := t.TempDir()
	c := homeIn(t, dir)
	before := tree(t, dir)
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
	_, err := os.Lstat(c.Places.Receipt)
	recorded := err == nil
	if n == all {
		if got, err := words[j.word](c, releaseOf("B")); got != j.done {
			t.Errorf("every step taken, %s says %q, %v; want %q", j.word, got, err, j.done)
		}
	}
	paste(t, c)
	if _, err := Uninstall(c); err != nil {
		t.Fatal(err)
	}
	after := tree(t, dir)
	if !recorded {
		maps.DeleteFunc(after, func(p string, e entry) bool { return e.info.IsDir() && before[p].info == nil })
	}
	sameTree(t, before, after)
	return all, file != ""
}

// entry is one thing below a directory: what it is, and a file's content or a
// link's target.
type entry struct {
	info    fs.FileInfo
	content string
}

func (e entry) same(o entry) bool { return e.info.Mode() == o.info.Mode() && e.content == o.content }

// tree is everything below dir by its path.
func tree(t *testing.T, dir string) map[string]entry {
	t.Helper()
	all := map[string]entry{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		e := entry{}
		if e.info, err = os.Lstat(p); err != nil {
			return err
		}
		os.SameFile(e.info, e.info) // Windows looks up which file it is only when asked
		switch {
		case e.info.Mode()&fs.ModeSymlink != 0:
			e.content, err = os.Readlink(p)
		case !d.IsDir():
			var data []byte
			data, err = os.ReadFile(p)
			e.content = string(data)
		}
		all[p] = e
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func sameTree(t *testing.T, before, after map[string]entry) {
	t.Helper()
	if !maps.EqualFunc(before, after, entry.same) {
		t.Errorf("before %q, after %q", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
	}
}

// oneChange fails the test when a step that led from was to is changed more
// than one thing — a file written, a file or directory made or removed, or a
// file renamed — and returns the file it wrote, "" when it wrote none.
func oneChange(t *testing.T, was, is map[string]entry) (wrote string) {
	t.Helper()
	var gone, changed []string
	for p := range was {
		if _, there := is[p]; !there {
			gone = append(gone, p)
		}
	}
	for p, e := range is {
		if old, there := was[p]; !there || !old.same(e) {
			changed = append(changed, p)
		}
	}
	renamed := len(gone) == 1 && len(changed) == 1 && os.SameFile(was[gone[0]].info, is[changed[0]].info)
	if len(gone)+len(changed) > 1 && !renamed {
		t.Errorf("one step changed more than one thing, so a stop within it is not seen here: gone %q, new or changed %q", gone, changed)
	}
	if len(gone) == 0 && len(changed) == 1 && !is[changed[0]].info.IsDir() {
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
		if err == nil {
			_, err = contract.Decode(data)
		}
		if err != nil {
			t.Errorf("the manifest %s is broken: %v", e.Name(), err)
		}
	}
}
