package registry_test

// The components directory as the root reads it, in process (intent:
// 「清单判定…在 internal/ 与 shared/ 里进程内测」). Each test builds its own
// directory under t.TempDir.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

type dir struct {
	t    *testing.T
	path string
	bin  string // where the programs the manifests name would be; the registry never touches them
}

// program is an absolute path a good manifest may name on this system: on
// Windows a program is an .exe (contract: program_not_exe), so the samples
// carry it there (first run on the hosted Windows machine: without it every
// good sample was set aside as program_not_exe). What each test checks is
// unchanged.
func program(dir, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, name)
}

func (d *dir) prog(name string) string { return program(d.bin, name) }

func newDir(t *testing.T) *dir {
	base := t.TempDir()
	d := &dir{t: t, path: filepath.Join(base, "components"), bin: filepath.Join(base, "bin")}
	if err := os.MkdirAll(d.path, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *dir) write(name, content string) {
	d.t.Helper()
	if err := os.WriteFile(filepath.Join(d.path, name), []byte(content), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

// manifest writes <component>.json claiming words (name → description).
func (d *dir) manifest(component, program string, words ...string) {
	d.t.Helper()
	ws := ""
	for i, w := range words {
		if i > 0 {
			ws += ", "
		}
		ws += fmt.Sprintf(`{"name": %q, "description": "%s of %s"}`, w, w, component)
	}
	d.write(component+".json", fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": [%s]}`,
		contract.FormatVersion, contract.FormatVersion, program, ws))
}

func (d *dir) load() *registry.Registry {
	d.t.Helper()
	r, err := registry.Load(d.path)
	if err != nil {
		d.t.Fatalf("Load(%s): %v", d.path, err)
	}
	if r == nil {
		d.t.Fatalf("Load(%s) returned no registry", d.path)
	}
	return r
}

// sameWords compares the fields the root uses, so an added field is not a
// change of what is being checked.
func sameWords(got, want []registry.Word) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.Name != w.Name || g.Description != w.Description || g.Component != w.Component || g.Program != w.Program {
			return false
		}
	}
	return true
}

// Intent 测什么「`mingos --help` 列出装了哪些词」:「两张好清单…列出两家的词、说明与认领者」.
// Oracle: the manifests written above — every word with its description,
// the component named after its file, the program it points at; sorted by
// word; nothing set aside, no conflict.
func TestTwoGoodManifestsGiveEveryWordWithItsClaimant(t *testing.T) {
	d := newDir(t)
	d.manifest("alpha", d.prog("compa"), "x", "y")
	d.manifest("beta", d.prog("compb"), "z")
	r := d.load()
	want := []registry.Word{
		{Name: "x", Description: "x of alpha", Component: "alpha", Program: d.prog("compa")},
		{Name: "y", Description: "y of alpha", Component: "alpha", Program: d.prog("compa")},
		{Name: "z", Description: "z of beta", Component: "beta", Program: d.prog("compb")},
	}
	if !sameWords(r.Words, want) {
		t.Errorf("Words = %+v\nwant %+v", r.Words, want)
	}
	if len(r.Broken) != 0 || len(r.Conflicts) != 0 {
		t.Errorf("Broken %+v, Conflicts %+v; want none", r.Broken, r.Conflicts)
	}
}

// Intent 测什么「一个组件都没有……照样退 0」:「组件目录不存在与目录为空两种，各…词列表为空」.
// Oracle: plan 「五」第 4 样「组件目录不存在，算一个组件都没装」. Positive control
// in the same test: a path that exists but is a regular file cannot be read
// as a directory — Load must report it, so "missing means empty" is not
// "any error means empty".
func TestMissingOrEmptyDirectoryHoldsNoComponentsButAnUnreadableOneIsAnError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not", "there")
	empty := t.TempDir()
	for name, p := range map[string]string{"missing": missing, "empty": empty} {
		r, err := registry.Load(p)
		if err != nil {
			t.Errorf("%s directory: Load error %v; want no components and no error", name, err)
			continue
		}
		if r == nil || len(r.Words)+len(r.Broken)+len(r.Conflicts) != 0 {
			t.Errorf("%s directory: Load = %+v; want nothing", name, r)
		}
	}
	file := filepath.Join(t.TempDir(), "components")
	if err := os.WriteFile(file, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Load(file); err == nil {
		t.Errorf("Load of a path that is a regular file returned no error; it exists and cannot be read as a directory")
	}
}

// Intent 测什么「清单坏了只隔离那一张」:「解析不了、版本太新、`program` 非绝对路径、词不合字符集
// 各一张，与一张好清单并存：好的照常…帮助里逐张列出坏在哪」. Plan: files not ending in
// .json are ignored. Oracle: each bad file listed once with its problem
// code; the good manifest's word still there.
func TestBrokenManifestsAreSetAsideOneByOne(t *testing.T) {
	d := newDir(t)
	d.manifest("good", d.prog("comp"), "ok")
	good := fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": [{"name": "half", "description": "h"}]}`,
		contract.FormatVersion, contract.FormatVersion, d.prog("comp"))
	d.write("cut.json", good[:len(good)/2])
	d.write("newer.json", fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": []}`,
		contract.FormatVersion+1, contract.FormatVersion+1, d.prog("comp")))
	d.manifest("relative", "bin/comp", "rel")
	d.manifest("badword", d.prog("comp"), "Bad")
	// Plan 第 1 样「词与组件名的字符集」: the component's name is the file name.
	d.manifest("My-Comp", d.prog("comp"), "fine")
	d.write("README.txt", "not a manifest, ignored")
	// A manifest that cannot be read at all (here a directory with the
	// name of one) is set aside like the others, not a reason to give up
	// on the whole directory (review r1 M11b).
	if err := os.Mkdir(filepath.Join(d.path, "unreadable.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := d.load()
	got := map[string]contract.Problem{}
	for _, b := range r.Broken {
		if _, dup := got[b.File]; dup {
			t.Errorf("%s listed twice in Broken", b.File)
		}
		got[b.File] = b.Problem
	}
	if p, ok := got["unreadable.json"]; !ok || p == "" {
		t.Errorf("unreadable.json not set aside with a problem: %v", got)
	}
	delete(got, "unreadable.json")
	want := map[string]contract.Problem{
		"cut.json": "unparsable", "newer.json": "too_new",
		"relative.json": "program_not_absolute", "badword.json": "invalid_word",
		"My-Comp.json": "invalid_component_name",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Broken = %v; want %v (README.txt is not a manifest)", got, want)
	}
	if len(r.Words) != 1 || r.Words[0].Name != "ok" || r.Words[0].Component != "good" {
		t.Errorf("Words = %+v; want only ok from good", r.Words)
	}
}

// Intent 测什么「两张清单抢同一个词」:「这个词…报出两家，别的词照常」. Oracle: the word
// both claim is listed as a conflict naming both components (sorted) and is
// not forwardable; the other component's other word still is.
func TestAWordTwoComponentsClaimIsAConflictAndTheRestStillWorks(t *testing.T) {
	d := newDir(t)
	d.manifest("beta", d.prog("compb"), "dup")
	d.manifest("alpha", d.prog("compa"), "dup", "solo")
	r := d.load()
	if len(r.Conflicts) != 1 || r.Conflicts[0].Word != "dup" || !reflect.DeepEqual(r.Conflicts[0].Components, []string{"alpha", "beta"}) {
		t.Errorf("Conflicts = %+v; want one: dup, claimed by alpha and beta", r.Conflicts)
	}
	if len(r.Words) != 1 || r.Words[0].Name != "solo" || r.Words[0].Component != "alpha" {
		t.Errorf("Words = %+v; want only solo from alpha (dup is in conflict)", r.Words)
	}
	if len(r.Broken) != 0 {
		t.Errorf("Broken = %+v; a conflict breaks no manifest", r.Broken)
	}
}

// Review r3 L7: manifests are often installed as symbolic links. Oracle: a
// link to a good manifest is claimed like a file; a link to nothing is set
// aside, not silently dropped.
func TestLinkedManifestsAreReadAndADeadLinkIsSetAside(t *testing.T) {
	d := newDir(t)
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "real.json"), []byte(fmt.Sprintf(
		`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": [{"name": "linked", "description": "l"}]}`,
		contract.FormatVersion, contract.FormatVersion, d.prog("comp"))), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "real.json"), filepath.Join(d.path, "linked.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "gone.json"), filepath.Join(d.path, "dead.json")); err != nil {
		t.Fatal(err)
	}
	r := d.load()
	if len(r.Words) != 1 || r.Words[0].Name != "linked" || r.Words[0].Component != "linked" {
		t.Errorf("Words = %+v; want linked from the linked manifest", r.Words)
	}
	if len(r.Broken) != 1 || r.Broken[0].File != "dead.json" || r.Broken[0].Problem == "" {
		t.Errorf("Broken = %+v; want dead.json set aside with a problem", r.Broken)
	}
}

// Intent 测什么「认领了却起不来」:「清单本身不判坏」, plan「读清单时不碰 program 指的那个文件」.
// Oracle: a manifest whose program does not exist loads like any other.
func TestAMissingProgramDoesNotBreakItsManifest(t *testing.T) {
	d := newDir(t)
	d.manifest("ghost", program(filepath.Join(t.TempDir(), "no", "such"), "program"), "boo")
	r := d.load()
	if len(r.Broken) != 0 || len(r.Words) != 1 || r.Words[0].Name != "boo" {
		t.Errorf("Load = %+v; want the word boo and nothing broken", r)
	}
}

// 开发标准 1.4「存在性探测分清『确认没有』与『探测失败』」(code review r1 中4): the
// components directory counts as missing only when the whole path is
// confirmed absent. Oracle: a directory whose parent is a link to nothing
// (an unmounted disk, say) cannot be read — Load reports it, rather than
// "no components installed"; control in the same test: the same path with
// a real, empty parent is missing, and holds nothing.
func TestADeadLinkAboveTheDirectoryIsAnErrorNotNothingInstalled(t *testing.T) {
	base := t.TempDir()
	if err := os.Symlink(filepath.Join(base, "unmounted"), filepath.Join(base, "mingos")); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Load(filepath.Join(base, "mingos", "components")); err == nil {
		t.Errorf("Load below a dead link returned no error; the directory could not be looked at, it is not confirmed absent")
	}
	// Two levels up as well (review r6 中1): the whole path, not one more step.
	high := t.TempDir()
	if err := os.Symlink(filepath.Join(high, "unmounted"), filepath.Join(high, "share")); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Load(filepath.Join(high, "share", "mingos", "components")); err == nil {
		t.Errorf("Load two levels below a dead link returned no error; it is not confirmed absent")
	}
	real := t.TempDir()
	if err := os.Mkdir(filepath.Join(real, "mingos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r, err := registry.Load(filepath.Join(real, "mingos", "components")); err != nil || len(r.Words)+len(r.Broken) != 0 {
		t.Errorf("control: Load below a real parent = %+v, %v; want nothing and no error", r, err)
	}
}
