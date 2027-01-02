package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

type spaceWorld struct {
	*testing.T
	bin, home, tools string
	system           bool // new without --language is left so, under a Chinese LANG
}

func (w spaceWorld) check(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

func (w spaceWorld) read(file string) []byte {
	w.Helper()
	data, err := os.ReadFile(file)
	w.check(err)
	return data
}

func (w spaceWorld) command(bin string, args ...string) *exec.Cmd {
	ctx, cancel := context.WithTimeout(w.Context(), time.Minute)
	w.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "HOME="+w.home, "USERPROFILE="+w.home, "LOCALAPPDATA="+w.home,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GOTOOLCHAIN=local")
	return cmd
}

func (w spaceWorld) git(dir string, args ...string) string {
	w.Helper()
	cmd := w.command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(cmd.Env, "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
	out, err := cmd.Output()
	if err != nil {
		w.Fatalf("git %q: %v, %s", args, err, out)
	}
	return string(out)
}

type spaceItem struct {
	ID, Path string
	Missing  bool
	Error    string
}

type spaceAnswer struct {
	Program, Code, Message, Hint, ID, Path, Source string
	Places                                         map[string]string
	Spaces                                         []spaceItem
	MissingRoles                                   []string `json:"missing_roles"`
	raw                                            string
}

func (w spaceWorld) run(code string, args ...string) spaceAnswer {
	w.Helper()
	return w.from(w.home, code, args...)
}

func (w spaceWorld) from(dir, code string, args ...string) spaceAnswer {
	w.Helper()
	// The computer's language is not this test's to set: without one named here,
	// what new makes would depend on who runs it.
	if args[0] == "new" && !w.system && !slices.Contains(args, "--language") {
		args = append(slices.Clip(args), "--language", "en")
	}
	cmd := w.command(w.bin, append([]string{"space"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Env, "PWD="+dir, "PATH="+w.tools, "OneDrive="+filepath.Join(w.home, "sync"))
	if args[0] == "new" {
		cmd.Env = append(cmd.Env, "GIT_DIR="+filepath.Join(w.home, "elsewhere"), "GIT_TEMPLATE_DIR="+filepath.Join(w.home, "template"))
	}
	if w.system {
		cmd.Env = append(cmd.Env, "LC_ALL=", "LANG=zh_CN.UTF-8")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var got spaceAnswer
	exit := 0
	if code != "" {
		exit = 3
	}
	if _, failed := err.(*exec.ExitError); err != nil && !failed {
		w.Fatalf("space %q: %v", args, err)
	}
	if json.Unmarshal(out, &got) != nil || got.Program != "mingos-space" || cmd.ProcessState.ExitCode() != exit || got.Code != code || stderr.Len() != 0 {
		w.Fatalf("space %q: want exit %d, code %q; got %v, stdout %q, stderr %q", args, exit, code, err, out, &stderr)
	}
	got.raw = string(out)
	return got
}

func (w spaceWorld) list(want ...spaceItem) {
	w.Helper()
	got := w.run("", "list").Spaces
	if got == nil || len(got) != len(want) {
		w.Fatalf("list: got %+v; want %+v", got, want)
	}
	for _, item := range want {
		if !slices.Contains(got, item) {
			w.Fatalf("list lacks %+v: %+v", item, got)
		}
	}
}

func (w spaceWorld) move(from, to string) {
	w.Helper()
	w.check(os.MkdirAll(filepath.Dir(to), 0755))
	w.check(os.Rename(from, to))
}

// found is how list shows a space registered at recorded and since moved to now.
// Linux gives a folder no number mingos can ask for: there it stays lost.
func found(id, recorded, now string) spaceItem {
	if runtime.GOOS == "linux" {
		return spaceItem{id, recorded, true, ""}
	}
	return spaceItem{id, now, false, ""}
}

type spaceFile struct {
	info os.FileInfo
	data string
}

func (w spaceWorld) tree(root string) map[string]spaceFile {
	files := map[string]spaceFile{}
	w.check(filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		var data string
		if info.Mode().IsRegular() {
			data = string(w.read(p))
		} else if info.Mode()&os.ModeSymlink != 0 {
			data, err = os.Readlink(p)
		}
		os.SameFile(info, info) // Windows looks up file identity lazily.
		files[p] = spaceFile{info, data}
		return err
	}))
	return files
}

func (w spaceWorld) preserved(root string, before map[string]spaceFile, growing bool) {
	w.Helper()
	after := w.tree(root)
	for p, f := range before {
		g, ok := after[p]
		if !ok || !os.SameFile(f.info, g.info) || f.data != g.data || f.info.Mode() != g.info.Mode() ||
			(!growing || !f.info.IsDir()) && !f.info.ModTime().Equal(g.info.ModTime()) {
			w.Errorf("changed or removed %s", p)
		}
	}
	if !growing && len(after) != len(before) {
		w.Errorf("%s: %d entries, previously %d", root, len(after), len(before))
	}
}

const (
	spaceMark = ".mingos/identity.json"
	spaceList = ".mingos/space/spaces.jsonl"
)

// Each command must find the same space after the previous process has left.
func TestSpace(t *testing.T) {
	build := spaceWorld{T: t, bin: filepath.Join(t.TempDir(), "mingos-space.exe"), home: t.TempDir(), tools: t.TempDir()}
	git, err := exec.LookPath("git")
	build.check(err)
	if runtime.GOOS == "windows" {
		build.tools = filepath.Dir(git)
	} else {
		build.check(os.Symlink(git, filepath.Join(build.tools, "git")))
	}
	if out, err := build.command("go", "build", "-buildvcs=false", "-o", build.bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	test := func(name string, check func(spaceWorld, string)) {
		t.Run(name, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			check(spaceWorld{T: t, bin: build.bin, home: home, tools: build.tools}, filepath.Join(home, "mingos"))
		})
	}
	// A first-time user must find every folder again and keep the same ID after removal.
	test("new_and_readd", func(w spaceWorld, root string) {
		w.check(os.Mkdir(filepath.Join(w.home, "template"), 0755))
		w.check(os.WriteFile(filepath.Join(w.home, "template", "unexpected"), nil, 0600))
		id := w.run("", "new").ID
		if _, err := os.Lstat(filepath.Join(w.home, "elsewhere")); !os.IsNotExist(err) {
			w.Errorf("new wrote to GIT_DIR: %v", err)
		}
		if id == "" || w.git(root, "rev-list", "--all") != "" {
			w.Fatal("new needs an ID and a repository without history")
		}
		if _, err := os.Lstat(filepath.Join(root, ".git/unexpected")); !os.IsNotExist(err) {
			w.Error("used GIT_TEMPLATE_DIR")
		}
		if got := strings.TrimSpace(w.git(root, "config", "--local", "--bool", "--get", "core.longpaths")); got != "true" {
			w.Errorf("core.longpaths: %q", got)
		}
		for _, dir := range strings.Fields(`. Secrets Playbooks Projects References Materials
			Materials/Reminders Materials/Memories Materials/Issues Materials/Notes Materials/Research
			Materials/Clippings Materials/Attachments Materials/Diagrams Materials/Templates`) {
			role := strings.ToLower(filepath.Base(dir))
			expected := map[string]any{"role": role, "min_reader_version": float64(1), "min_writer_version": float64(1)}
			if dir == "." {
				expected["role"], expected["id"] = "space", id
			}
			var mark map[string]any
			w.check(json.Unmarshal(w.read(filepath.Join(root, dir, spaceMark)), &mark))
			if !maps.Equal(mark, expected) {
				w.Errorf("%s: identity %v, want %v", dir, mark, expected)
			}
		}
		w.list(spaceItem{id, root, false, ""})
		for _, q := range []struct {
			args []string
			path string
		}{
			{[]string{"current"}, root}, {[]string{"folder", "reminders"}, filepath.Join(root, "Materials/Reminders")},
		} {
			if a := w.run("", q.args...); a.ID != id || a.Path != q.path || a.Source != "only" {
				w.Errorf("%v: want only space %s and %s; got %s", q.args, id, q.path, a.raw)
			}
		}
		before := w.tree(root)
		w.run("", "remove", id)
		w.list()
		w.preserved(root, before, false)
		if w.run("", "add", root).ID != id {
			w.Error("re-adding a space changed its ID")
		}
		w.list(spaceItem{id, root, false, ""})
	})
	// A project checkout and a shell's directory alias must not send work to the wrong space.
	test("enclosing", func(w spaceWorld, root string) {
		a := w.run("", "new").ID
		other := filepath.Join(w.home, "other")
		w.run("", "new", "--path", other)
		w.run("", "remove", a)
		if runtime.GOOS != "windows" {
			link := filepath.Join(other, "Projects", "alias")
			w.check(os.Symlink(filepath.Join(root, "Projects"), link))
			if got := w.from(link, "", "current"); got.ID != a || got.Path != root || got.Source != "current" {
				w.Errorf("shell alias points into %s: %s", root, got.raw)
			}
		}
		project, tree := filepath.Join(root, "Projects", "nested"), filepath.Join(w.home, "checkout")
		w.check(os.Mkdir(project, 0755))
		w.git(project, "init")
		w.git(project, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--allow-empty", "-m", "sample")
		w.git(project, "worktree", "add", "--detach", tree, "HEAD")
		if got := w.from(tree, "", "folder", "reminders"); got.ID != a || got.Path != filepath.Join(root, "Materials/Reminders") {
			w.Errorf("wanted the space around %s: %s", project, got.raw)
		}
		if runtime.GOOS != "windows" {
			left, parent := w.TempDir(), filepath.Join(w.home, "real")
			alias := filepath.Join(left, "alias")
			w.check(os.MkdirAll(filepath.Join(parent, "inner"), 0755))
			w.check(os.Symlink(filepath.Join(parent, "inner"), alias))
			for _, base := range []string{left, parent} {
				w.check(os.Mkdir(filepath.Join(base, "existing"), 0755))
			}
			before, listed := w.tree(left), w.run("", "list").Spaces
			// Joining the arguments before the call would erase the very ".." being checked.
			for _, sample := range []struct {
				cwd, name string
				args      []string
			}{
				{left, "existing", []string{"add", "alias/../existing"}},
				{alias, "relative", []string{"new", "--path", "../relative"}},
				{w.home, "absolute", []string{"new", "--path", alias + "/../absolute"}},
			} {
				got := w.from(sample.cwd, "", sample.args...)
				want := filepath.Join(parent, sample.name)
				listed = append(listed, spaceItem{got.ID, want, false, ""})
				if _, err := os.Stat(filepath.Join(want, spaceMark)); got.Path != want || err != nil {
					w.Errorf("%v should register %s alone: %s", sample.args, want, got.raw)
				}
			}
			w.preserved(left, before, false)
			w.list(listed...)
		}
	})
	// An existing Git directory, even reached through an alias, must not be reconfigured.
	test("existing_git", func(w spaceWorld, root string) {
		w.check(os.Mkdir(root, 0755))
		repo := root
		if runtime.GOOS != "windows" {
			repo = w.TempDir()
			w.check(os.Symlink(filepath.Join(repo, ".git"), filepath.Join(root, ".git")))
		}
		w.git(repo, "init")
		w.git(repo, "config", "--local", "core.longpaths", "false")
		// The link and its destination can change independently.
		for _, base := range slices.Compact([]string{root, repo}) {
			dir := filepath.Join(base, ".git")
			defer w.preserved(dir, w.tree(dir), false)
		}
		w.run("", "add", root)
		w.run("", "new")
	})
	// A renamed collection must not send its owner's cases into history.
	test("renamed_references", func(w spaceWorld, root string) {
		w.run("", "new")
		dir := filepath.Join(root, "Cases")
		w.check(os.Rename(filepath.Join(root, "References"), dir))
		w.check(os.WriteFile(filepath.Join(dir, "private.md"), []byte("example"), 0600))
		w.git(root, "add", "--", "Cases")
		if got := w.git(root, "ls-files", "--", "Cases"); got != "Cases/.gitignore\nCases/.mingos/identity.json\n" {
			w.Errorf("staged in Cases: %q", got)
		}
	})
	// Moving reminders into a third-level folder must not split the user's work.
	test("moved_reminders", func(w spaceWorld, root string) {
		w.run("", "new")
		old, moved := filepath.Join(root, "Materials/Reminders"), filepath.Join(root, "Materials/Misc/Today")
		w.check(os.Mkdir(filepath.Dir(moved), 0755))
		w.check(os.Rename(old, moved))
		project := filepath.Join(root, "Projects/Solo")
		w.check(os.Mkdir(project, 0755))
		w.git(project, "init")
		for _, dir := range []string{"Projects/Solo/Tasks", "Materials/Misc/Deep/Tasks"} {
			w.check(os.CopyFS(filepath.Join(root, dir), os.DirFS(moved)))
		}
		w.run("", "new")
		if a := w.run("", "folder", "reminders"); a.Path != moved {
			w.Errorf("wanted %s, got %s", moved, a.raw)
		}
		if _, err := os.Lstat(old); !os.IsNotExist(err) {
			w.Errorf("a second reminders folder at %s: %v", old, err)
		}
		w.check(os.CopyFS(old, os.DirFS(moved)))
		w.run("duplicate_folder", "folder", "reminders")
		// Neither filling nor registering a conflicting space may start writing.
		w.check(os.Rename(filepath.Join(root, ".git"), filepath.Join(w.home, "saved")))
		for _, args := range [][]string{{"new"}, {"add", root}} {
			if args[0] == "add" {
				w.check(os.Remove(filepath.Join(root, spaceMark)))
			}
			before := w.tree(w.home)
			w.run("duplicate_folder", args...)
			w.preserved(w.home, before, false)
		}
	})
	// Adding a populated directory must not silently rebuild or replace the owner's files.
	test("only_fill_on_request", func(w spaceWorld, root string) {
		refs := filepath.Join(root, "References")
		w.check(os.MkdirAll(refs, 0755))
		w.check(os.WriteFile(filepath.Join(refs, ".gitignore"), []byte("custom\n"), 0600))
		w.check(os.Mkdir(filepath.Join(root, "Unknown"), 0755))
		if runtime.GOOS != "windows" {
			w.check(os.Symlink("References", filepath.Join(root, "alias")))
		}
		before := w.tree(w.home)
		w.run("not_empty", "new")
		w.preserved(w.home, before, false)
		addedSpace := w.run("", "add", root)
		slices.Sort(addedSpace.MissingRoles)
		if strings.Contains(addedSpace.raw, "Unknown") || !slices.Equal(addedSpace.MissingRoles, strings.Fields("attachments clippings diagrams issues materials memories notes playbooks projects reminders research secrets templates")) {
			w.Errorf("expected only missing roles: %s", addedSpace.raw)
		}
		w.list(spaceItem{addedSpace.ID, root, false, ""})
		w.preserved(w.home, before, true)
		for p := range w.tree(root) {
			if _, old := before[p]; !old && p != filepath.Join(root, ".mingos") && p != filepath.Join(root, spaceMark) &&
				p != filepath.Join(refs, ".mingos") && p != filepath.Join(refs, spaceMark) {
				w.Errorf("add also created %s", p)
			}
		}
		for _, dir := range []string{root, refs} {
			w.read(filepath.Join(dir, spaceMark))
		}
		registered := w.tree(root)
		registry := filepath.Join(w.home, ".mingos/space")
		listed := w.tree(registry)
		if got := w.run("", "new", "--language", "zh"); strings.Contains(got.raw, "Unknown") {
			w.Errorf("unrelated directory reported: %s", got.raw)
		}
		w.preserved(root, registered, true)
		w.preserved(registry, listed, false)
		added := w.tree(root)
		for p := range registered {
			delete(added, p)
		}
		for _, d := range strings.Fields("保险箱 武器库 工作区 资料箱 资料箱/待办 资料箱/记忆 资料箱/议题 资料箱/笔记 资料箱/调研 资料箱/收藏 资料箱/附件 资料箱/图表 资料箱/模板") {
			for _, suffix := range []string{"", ".mingos", spaceMark} {
				p := filepath.Join(root, d, suffix)
				if _, ok := added[p]; !ok {
					w.Errorf("missing %s", p)
				}
				delete(added, p)
			}
		}
		delete(added, filepath.Join(root, ".gitattributes"))
		for p := range added {
			if g := filepath.Join(root, ".git"); p != g && !strings.HasPrefix(p, g+string(filepath.Separator)) {
				w.Errorf("unexpected %s", p)
			}
		}
		done := w.tree(w.home)
		w.run("", "new", "--language", "zh")
		w.preserved(w.home, done, false)
	})
	// An alias for the home must not turn the home itself into a space.
	test("refuse_home", func(w spaceWorld, root string) {
		target := w.home
		if runtime.GOOS != "windows" {
			target = filepath.Join(w.TempDir(), "alias")
			w.check(os.Symlink(w.home, target))
		}
		before := w.tree(w.home)
		w.run("unsafe_path", "add", target)
		w.preserved(w.home, before, false)
	})
	// A protected location can hold an existing space but must not receive a new one.
	test("protected", func(w spaceWorld, root string) {
		dirs := []string{"Desktop", "Documents", "Downloads"}
		if runtime.GOOS == "windows" {
			dirs = append(dirs, "sync/other")
		}
		for _, name := range dirs {
			dir := filepath.Join(w.home, name)
			w.check(os.MkdirAll(dir, 0755))
			w.run("unsafe_path", "new", "--path", filepath.Join(dir, "fresh"))
			if _, err := os.Lstat(filepath.Join(dir, "fresh")); !os.IsNotExist(err) {
				w.Errorf("wrote in %s", dir)
			}
			if a := w.run("", "add", dir); !strings.Contains(strings.ToLower(a.raw), "warn") {
				w.Errorf("missing warning: %s", a.raw)
			}
		}
	})
	// One damaged space must not hide another or prevent removal by ID.
	test("damaged_entry", func(w spaceWorld, root string) {
		id := w.run("", "new").ID
		other := filepath.Join(w.home, "other")
		good := w.run("", "new", "--path", other).ID
		file := filepath.Join(root, spaceMark)
		w.check(os.WriteFile(file, []byte("{"), 0600))
		items := w.run("", "list").Spaces
		healthy := spaceItem{good, other, false, ""}
		if len(items) != 2 || !slices.Contains(items, healthy) || !slices.ContainsFunc(items, func(s spaceItem) bool { return s.ID == id && s.Path == root && strings.Contains(s.Error, file) }) {
			w.Fatalf("wanted just %s marked broken: %+v", id, items)
		}
		w.run("", "remove", id)
		w.list(healthy)
	})
	// Someone using the old ID must never be sent to a new space at the same address.
	test("lost_identity", func(w spaceWorld, root string) {
		old := w.run("", "new").ID
		mark := filepath.Join(root, spaceMark)
		w.check(os.WriteFile(mark, []byte("{"), 0600))
		before := w.tree(w.home)
		if a := w.run("io_failed", "add", root); !strings.Contains(a.Message, mark) {
			w.Errorf("missing damaged path: %s", a.raw)
		}
		w.preserved(w.home, before, false)
		w.check(os.Remove(mark))
		id := w.run("", "add", root).ID
		if old == "" || id == "" || id == old {
			w.Fatalf("IDs before and after losing identity: %q, %q", old, id)
		}
		w.list(spaceItem{old, root, true, ""}, spaceItem{id, root, false, ""})
		w.run("space_missing", "folder", "reminders", "--space", old)
	})
	// A plain copy is not permission to switch a user's space.
	test("duplicate", func(w spaceWorld, root string) {
		w.check(os.Mkdir(root, 0755))
		id := w.run("", "add", root).ID
		other := filepath.Join(w.home, "copy")
		w.check(os.CopyFS(other, os.DirFS(root)))
		before := w.tree(w.home)
		a := w.run("duplicate_space", "add", other)
		w.preserved(w.home, before, false)
		for _, s := range []string{root, other, "identity.json", "space add"} {
			if !strings.Contains(a.Message+a.Hint, s) {
				w.Errorf("duplicate report lacks %q: %s", s, a.raw)
			}
		}
		w.list(spaceItem{id, root, false, ""})
		// Renaming the original to keep it does not make it gone: both are there
		// and neither may be guessed. Linux cannot find the renamed one.
		kept := root + ".old"
		w.move(root, kept)
		if runtime.GOOS != "linux" {
			before = w.tree(w.home)
			a = w.run("duplicate_space", "add", other)
			w.preserved(w.home, before, false)
			for _, s := range []string{kept, other} {
				if !strings.Contains(a.Message, s) {
					w.Errorf("duplicate report lacks %q: %s", s, a.raw)
				}
			}
			// Whoever means the copy to take over and only hears how to keep it
			// apart deletes the copy's mark and loses the ID. "take over" is the
			// agreed wording for that second way.
			if !strings.Contains(a.Hint, "take over") {
				w.Errorf("the hint must also say how the copy can take over: %s", a.raw)
			}
		}
		// The other way out: the copy takes over once the kept one gives up its mark.
		w.check(os.Remove(filepath.Join(kept, spaceMark)))
		if got := w.run("", "add", other); got.ID != id {
			w.Errorf("the copy should take over %s: %s", id, got.raw)
		}
		w.list(spaceItem{id, other, false, ""})
	})
	// Filling an existing space must leave a user's decision to track cases intact.
	test("registered_references", func(w spaceWorld, root string) {
		w.check(os.MkdirAll(filepath.Join(root, "References"), 0755))
		w.run("", "add", root)
		w.read(filepath.Join(root, "References", spaceMark))
		w.run("", "new")
		if _, err := os.Lstat(filepath.Join(root, "References/.gitignore")); !os.IsNotExist(err) {
			w.Errorf("changed ignore policy of registered References: %v", err)
		}
	})
	// An unplugged drive must not be mistaken for an empty registry or silently dropped.
	test("missing_still_counts", func(w spaceWorld, root string) {
		lost := w.run("", "new").ID
		w.check(os.RemoveAll(root))
		a := w.run("space_missing", "current")
		if strings.Contains(a.raw, "space new") {
			w.Errorf("offered to recreate missing space: %s", a.raw)
		}
		id := w.run("", "new", "--path", filepath.Join(w.home, "other")).ID
		for _, args := range [][]string{{"current"}, {"folder", "reminders"}} {
			a = w.run("multiple_spaces", args...)
			if lost == "" || id == "" || !strings.Contains(a.raw, lost) || !strings.Contains(a.raw, id) ||
				args[0] == "current" && (strings.Contains(a.raw, "--space") || strings.TrimSpace(a.Hint) == "") ||
				args[0] == "folder" && !regexp.MustCompile("folder.*--space[= ]").MatchString(a.Hint) {
				w.Errorf("%v: expected a choice between %s and %s: %s", args, lost, id, a.raw)
			}
		}
	})
	// A renamed or moved space must be found again without being reported, however
	// often, and looking must write nothing. Registering it where it is now keeps
	// its ID and records the new path, once, and another folder number at the same
	// path too. Another space made at its old address does not take its place.
	test("moved", func(w spaceWorld, _ string) {
		old := filepath.Join(w.home, "a", "b", "mingos")
		id := w.run("", "new", "--path", old).ID
		first, now := filepath.Join(w.home, "renamed"), filepath.Join(w.home, "deep", "er", "again")
		ask := func(at string) {
			before := w.tree(w.home)
			w.list(found(id, old, at))
			for _, q := range []struct {
				args []string
				path string
			}{
				{[]string{"current"}, at}, {[]string{"folder", "reminders"}, filepath.Join(at, "Materials", "Reminders")},
			} {
				if runtime.GOOS == "linux" {
					w.run("space_missing", q.args...)
				} else if a := w.run("", q.args...); a.ID != id || a.Path != q.path || a.Source != "only" {
					w.Errorf("%v: want %s and %s; got %s", q.args, id, q.path, a.raw)
				}
			}
			w.preserved(w.home, before, false)
		}
		w.move(old, first)
		w.check(os.RemoveAll(filepath.Join(w.home, "a"))) // the old parents are gone too
		ask(first)
		w.move(first, now)
		ask(now)
		second := w.run("", "new", "--path", old).ID
		w.list(found(id, old, now), spaceItem{second, old, false, ""})
		file := filepath.Join(w.home, spaceList)
		written := w.read(file)
		if got := w.run("", "add", now); got.ID != id {
			w.Errorf("a moved space changed its ID: %s", got.raw)
		}
		var entry struct{ Action, ID, Path string }
		tail, ok := bytes.CutPrefix(w.read(file), written)
		if !ok || bytes.Count(tail, []byte("\n")) != 1 || json.Unmarshal(tail, &entry) != nil ||
			entry.Action != "add" || entry.ID != id || entry.Path != now {
			w.Errorf("want one record more, for %s: %q", now, tail)
		}
		before := w.tree(w.home)
		w.run("", "add", now)
		w.preserved(w.home, before, false)
		// Restored from a backup in place it is another folder at the same path:
		// registering it again must record that one, or it is lost once moved.
		restored, last := now+".restored", filepath.Join(w.home, "last")
		w.check(os.CopyFS(restored, os.DirFS(now)))
		w.check(os.RemoveAll(now))
		w.move(restored, now)
		w.run("", "add", now)
		w.move(now, last)
		w.list(found(id, now, last), spaceItem{second, old, false, ""})
	})
	// A space registered before folder numbers were recorded is listed as before
	// and lost once moved, until it is registered again where it is.
	test("old_entry", func(w spaceWorld, root string) {
		id := w.run("", "new").ID
		file, moved := filepath.Join(w.home, spaceList), filepath.Join(w.home, "moved")
		path, err := json.Marshal(root)
		w.check(err)
		old := fmt.Sprintf(`{"min_reader_version":1,"min_writer_version":1,"action":"add","id":%q,"path":%s}`+"\n", id, path)
		w.check(os.WriteFile(file, []byte(old), 0600))
		w.list(spaceItem{id, root, false, ""})
		w.move(root, moved)
		w.list(spaceItem{id, root, true, ""})
		w.move(moved, root)
		w.run("", "add", root)
		data := w.read(file)
		if !bytes.HasPrefix(data, []byte(old)) {
			w.Errorf("rewrote the old record: %q", data)
		}
		w.move(root, moved)
		w.list(found(id, root, moved))
		// An unplugged drive must leave the space lost, not the command searching
		// for ever.
		if runtime.GOOS == "windows" {
			drive := 'Z'
			for ; drive > 'D'; drive-- {
				if _, err := os.Stat(string(drive) + `:\`); err != nil {
					break
				}
			}
			gone := string(drive) + `:\gone\mingos`
			var entry map[string]any
			lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
			w.check(json.Unmarshal(lines[len(lines)-1], &entry))
			entry["path"] = gone
			line, err := json.Marshal(entry)
			w.check(err)
			w.check(os.WriteFile(file, append(line, '\n'), 0600))
			w.list(spaceItem{id, gone, true, ""})
		}
	})
	// A space thrown away, put inside another space, or deleted with a copy left
	// behind must be reported lost: answering with such a place would send the
	// user's work there. Anywhere else it is found, in between too.
	test("not_recovered", func(w spaceWorld, root string) {
		id := w.run("", "new").ID
		at := root
		to := func(name string) string {
			next := filepath.Join(w.home, filepath.FromSlash(name))
			w.move(at, next)
			at = next
			return next
		}
		lost := spaceItem{id, root, true, ""}
		w.list(found(id, root, to("plain/a")))
		// Every system's bin, whatever the letter case.
		for _, bin := range []string{".Trash/a", ".TRASHES/501/a", "$RECYCLE.BIN/S-1/a"} {
			to(bin)
			w.list(lost)
		}
		other := filepath.Join(w.home, "other")
		rest := spaceItem{w.run("", "new", "--path", other).ID, other, false, ""}
		to("other/Projects/a")
		w.list(lost, rest)
		w.list(found(id, root, to("plain/b")), rest)
		w.check(os.CopyFS(filepath.Join(w.home, "copy"), os.DirFS(at)))
		w.check(os.RemoveAll(at))
		w.list(lost, rest)
	})
	// A space made without naming a language takes the computer's, and --help must
	// say so, or whoever reads it goes on passing one. "system language" and
	// "leave --language out" are the agreed wording.
	test("system_language", func(w spaceWorld, _ string) {
		if said := w.run("", "--help").raw; strings.Contains(said, "default en") || !strings.Contains(said, "system language") ||
			strings.Contains(said, "for this conversation") || !strings.Contains(said, "leave --language out") {
			w.Errorf("--help must say that --language follows the system language and is left out unless asked for: %s", said)
		}
		w.system = true
		want := "Reminders"
		switch runtime.GOOS {
		case "darwin": // the system's own answer: no test can set it
			out, _ := w.command("/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
			if strings.HasPrefix(strings.TrimLeft(string(out), "( \n\""), "zh") {
				want = "待办"
			}
		case "linux": // by the LANG from sets
			want = "待办"
		case "windows": // a Chinese one is as right as an English one: only that it works
			want = ""
		}
		w.run("", "new")
		if got := w.run("", "folder", "reminders").Path; want != "" && filepath.Base(got) != want {
			w.Errorf("new without --language made %s; want a folder %s", got, want)
		}
	})
	// Folder names stay as they are made. In another language than the one chosen
	// in the settings, or guessed when those cannot be read, the user renames the
	// folders one by one.
	test("chosen_language", func(w spaceWorld, _ string) {
		w.system = true // new is left without --language
		file := filepath.Join(w.home, ".mingos/settings.json")
		w.check(os.Mkdir(filepath.Dir(file), 0755))
		// Both, so that one of them is not what the computer would give anyway.
		for language, folder := range map[string]string{"zh": "待办", "en": "Reminders"} {
			w.check(os.WriteFile(file, []byte(`{"language":"`+language+`"}`), 0600))
			id := w.run("", "new", "--path", filepath.Join(w.home, language)).ID
			if got := w.run("", "folder", "reminders", "--space", id).Path; filepath.Base(got) != folder {
				w.Errorf("with %s chosen, new made %s; want a folder %s", language, got, folder)
			}
		}
		w.check(os.WriteFile(file, []byte("{"), 0600))
		before, other := w.tree(w.home), filepath.Join(w.home, "other")
		if a := w.run("io_failed", "new", "--path", other); !strings.Contains(a.Message, file) {
			w.Errorf("missing damaged path: %s", a.raw)
		}
		w.preserved(w.home, before, false)
		w.run("", "new", "--path", other, "--language", "en")
	})
	// A misspelt tool is the panel's to tell of and must not keep the user from
	// making a space. A misspelt item does, so the error must name the file and
	// the word, or he cannot mend it.
	test("misspelt_settings", func(w spaceWorld, _ string) {
		w.system = true // new is left without --language
		file := filepath.Join(w.home, ".mingos/settings.json")
		w.check(os.Mkdir(filepath.Dir(file), 0755))
		w.check(os.WriteFile(file, []byte(`{"before_start":{"cluade":["gatekeeper"]}}`), 0600))
		w.run("", "new", "--path", filepath.Join(w.home, "one"))
		w.check(os.WriteFile(file, []byte(`{"before_strat":{"claude":["gatekeeper"]}}`), 0600))
		two := filepath.Join(w.home, "two")
		if a := w.run("io_failed", "new", "--path", two); !strings.Contains(a.Message, file) || !strings.Contains(a.Message, "before_strat") {
			w.Errorf("want the file and the misspelt item named: %s", a.raw)
		}
		if _, err := os.Lstat(two); !os.IsNotExist(err) {
			w.Errorf("made a space all the same: %v", err)
		}
	})
	// A truncated or newer entry must not be overwritten by an older writer.
	test("registry", func(w spaceWorld, root string) {
		id := w.run("", "new").ID
		file := w.run("", "--help").Places["spaces"]
		appended := func(action, args string) []byte {
			before := w.tree(file)[file]
			w.run("", action, args)
			after := w.tree(file)[file]
			tail, ok := strings.CutPrefix(after.data, before.data)
			if !os.SameFile(before.info, after.info) || !ok || strings.Count(tail, "\n") != 1 || !strings.HasSuffix(tail, "\n") {
				w.Fatalf("%s did not append a complete record to the original file", action)
			}
			return []byte(after.data)
		}
		data := appended("remove", id)
		if bytes.Count(data, []byte("\n")) != 2 {
			w.Fatalf("expected two complete records: %q", data)
		}
		first, last, _ := bytes.Cut(data, []byte("\n"))
		var entry map[string]any
		// The add record has a field an older writer does not know, so it is
		// writer version 2: an installed 0.4.0 then still reads the list.
		for _, r := range []struct {
			record []byte
			writer float64
		}{{first, 2}, {last, 1}} {
			entry = nil
			w.check(json.Unmarshal(r.record, &entry))
			if entry["min_reader_version"] != float64(1) || entry["min_writer_version"] != r.writer {
				w.Errorf("want writer version %v: %s", r.writer, r.record)
			}
		}
		if runtime.GOOS != "linux" {
			var number map[string]any
			w.check(json.Unmarshal(first, &number))
			for _, known := range []string{"min_reader_version", "min_writer_version", "action", "id", "path"} {
				delete(number, known)
			}
			// A string: Windows folder numbers do not fit in a JSON number.
			values := slices.Collect(maps.Values(number))
			if len(values) != 1 {
				w.Fatalf("want one more field, the folder number: %s", first)
			}
			if s, ok := values[0].(string); !ok || s == "" {
				w.Errorf("want the folder number as a string: %s", first)
			}
		}
		bad := func(tail []byte, detail string) {
			broken := bytes.Join([][]byte{first, tail}, []byte("\n"))
			w.check(os.WriteFile(file, broken, 0600))
			before := w.tree(w.home)
			a := w.run("io_failed", "add", root)
			w.preserved(w.home, before, false)
			if !strings.Contains(a.Message, file) || !regexp.MustCompile(`\b2\b`).MatchString(strings.ReplaceAll(a.Message, file, "")) ||
				detail != "" && (!strings.Contains(a.Message, detail) || !strings.Contains(strings.ToLower(a.Message), "version") || strings.Contains(a.Message, "[]")) {
				w.Errorf("expected line 2 diagnostic and unchanged file: %s", a.raw)
			}
		}
		bad(last[:len(last)-1], "")
		bad([]byte("{\n"), "")
		bad([]byte("{\"min_reader_version\":717,\"min_writer_version\":717,\"id\":[]}\n"), "717")
		entry["min_writer_version"], entry["future"] = 717, true
		newer, err := json.Marshal(entry)
		w.check(err)
		original := append(bytes.Join([][]byte{first, newer}, []byte("\n")), '\n')
		w.check(os.WriteFile(file, original, 0600))
		listed := w.tree(file)
		w.list()
		w.preserved(file, listed, false)
		appended("add", root)
		w.list(spaceItem{id, root, false, ""})
	})
}
