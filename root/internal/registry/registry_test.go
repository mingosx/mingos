package registry_test

// The components directory as the root reads it.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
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
// Windows a program is an .exe.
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
	d.write(component+".json", fmt.Sprintf(`{"min_reader_version": %d, "program": %q, "words": [%s]}`, contract.FormatVersion, program, ws))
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

// Every installed word must be there, and lead to its own program.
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

// A root alone, with no component yet, must work.
func TestMissingOrEmptyDirectoryHoldsNoComponents(t *testing.T) {
	for name, p := range map[string]string{"missing": filepath.Join(t.TempDir(), "not", "there"), "empty": t.TempDir()} {
		if r, err := registry.Load(p); err != nil || len(r.Words)+len(r.Broken)+len(r.Conflicts) != 0 {
			t.Errorf("%s directory: %+v, %v; want nothing and no error", name, r, err)
		}
	}
}

// One broken manifest must not take the other components away: the root's own
// tests see to that; here, the two that are broken by what the file is.
func TestWhatIsNoManifestIsSetAside(t *testing.T) {
	d := newDir(t)
	d.manifest("good", d.prog("comp"), "ok")
	d.manifest("My-Comp", d.prog("comp"), "fine") // the component's name is the file name
	d.write("README.txt", "not a manifest, ignored")
	if err := os.Mkdir(filepath.Join(d.path, "unreadable.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := d.load()
	got := map[string]contract.Problem{}
	for _, b := range r.Broken {
		got[b.File] = b.Problem
	}
	if want := map[string]contract.Problem{"My-Comp.json": "unparsable", "unreadable.json": "unreadable"}; !maps.Equal(got, want) {
		t.Errorf("Broken = %v; want %v", got, want)
	}
	if len(r.Words) != 1 || r.Words[0].Name != "ok" || r.Words[0].Component != "good" {
		t.Errorf("Words = %+v; want only ok from good", r.Words)
	}
}
