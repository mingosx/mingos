package main

import (
	"bytes"
	"context"
	"encoding/json"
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
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GOMODCACHE="+filepath.Join(w.home, "mod"), "GOTOOLCHAIN=local")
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
	cmd := w.command(w.bin, append([]string{"space"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Env, "PWD="+dir, "PATH="+w.tools, "OneDrive="+filepath.Join(w.home, "sync"))
	if args[0] == "new" {
		cmd.Env = append(cmd.Env, "GIT_DIR="+filepath.Join(w.home, "elsewhere"), "GIT_TEMPLATE_DIR="+filepath.Join(w.home, "template"))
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

const spaceMark = ".mingos/identity.json"

// Each command must find the same space after the previous process has left.
func TestSpace(t *testing.T) {
	build := spaceWorld{t, filepath.Join(t.TempDir(), "mingos-space.exe"), t.TempDir(), t.TempDir()}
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
			check(spaceWorld{t, build.bin, home, build.tools}, filepath.Join(home, "mingos"))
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
			parent := filepath.Join(w.home, "real")
			alias := filepath.Join(w.home, "alias")
			w.check(os.MkdirAll(filepath.Join(parent, "inner"), 0755))
			w.check(os.Symlink(filepath.Join(parent, "inner"), alias))
			for _, base := range []string{w.home, parent} {
				w.check(os.Mkdir(filepath.Join(base, "existing"), 0755))
			}
			// Joining the arguments before the call would erase the very ".." being checked.
			for _, sample := range []struct {
				cwd, name string
				args      []string
			}{
				{w.home, "existing", []string{"add", "alias/../existing"}},
				{alias, "relative", []string{"new", "--path", "../relative"}},
				{w.home, "absolute", []string{"new", "--path", alias + "/../absolute"}},
			} {
				got := w.from(sample.cwd, "", sample.args...)
				want := filepath.Join(parent, sample.name)
				_, wrong := os.Lstat(filepath.Join(w.home, sample.name, spaceMark))
				listed := slices.Contains(w.run("", "list").Spaces, spaceItem{got.ID, want, false, ""})
				if _, err := os.Stat(filepath.Join(want, spaceMark)); !listed || got.Path != want || err != nil || !os.IsNotExist(wrong) {
					w.Errorf("%v should register %s alone: %s", sample.args, want, got.raw)
				}
			}
		}
	})
	// An existing Git directory, even reached through an alias, must not be reconfigured.
	test("existing_git", func(w spaceWorld, root string) {
		w.check(os.Mkdir(root, 0755))
		repo := root
		if runtime.GOOS != "windows" {
			repo = w.TempDir()
			link, lower := filepath.Join(root, ".GIT"), filepath.Join(root, ".git")
			w.check(os.Symlink(filepath.Join(repo, ".git"), link))
			if _, err := os.Lstat(lower); os.IsNotExist(err) {
				w.check(os.Rename(link, lower))
			}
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
		w.check(os.Rename(root, filepath.Join(w.home, "moved")))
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
	// A truncated or newer entry must not be overwritten by an older writer.
	test("registry", func(w spaceWorld, root string) {
		id := w.run("", "new").ID
		file := filepath.Join(w.home, ".mingos/space/spaces.jsonl")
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
		for _, record := range [][]byte{first, last} {
			entry = nil
			w.check(json.Unmarshal(record, &entry))
			if entry["min_reader_version"] != float64(1) || entry["min_writer_version"] != float64(1) {
				w.Errorf("missing versions: %s", record)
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
