package install

// The homes the tests here install into, the releases they install, and what
// is in a home afterwards.

import (
	"debug/macho"
	"encoding/binary"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/components/install/internal/release"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// shared are the directories of a home that belong to every program, not to
// mingos.
func shared() []string {
	if runtime.GOOS == "windows" {
		return []string{"Programs"}
	}
	return []string{".local", ".local/bin"}
}

// configOf is the home dir, as it is.
func configOf(t *testing.T, dir string) Config {
	t.Helper()
	places, err := layout.Resolve(basedir.Env{Home: dir, LocalAppData: dir, UserProfile: dir})
	if err != nil {
		t.Fatal(err)
	}
	c := Config{Places: places}
	c.Places.Programs = []layout.Program{*c.program("mingos-install"), places.Command()}
	return c
}

// choose adds optional programs to the release table before the command.
func choose(c Config, names ...string) Config {
	bin := filepath.Dir(c.installer())
	for _, name := range names {
		program := "mingos-" + name
		p := layout.Program{Name: program, Path: filepath.Join(bin, program+layout.Exe), Manifest: filepath.Join(bin, name+".json")}
		c.Places.Programs = slices.Insert(c.Places.Programs, len(c.Places.Programs)-1, p)
	}
	return c
}

// homeIn is configOf's with the shared directories and a user's PATH (startUp).
func homeIn(t *testing.T, dir string) Config {
	t.Helper()
	for _, d := range shared() {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return startUp(t, dir, configOf(t, dir))
}

// onlyShared checks that dir holds the shared directories, startUpFile, no more.
func onlyShared(t *testing.T, dir string) {
	t.Helper()
	var want []string
	for _, d := range append(shared(), ".") {
		want = append(want, filepath.Join(dir, d))
	}
	slices.Sort(want)
	all := tree(t, dir)
	delete(all, filepath.Join(dir, startUpFile))
	if got := slices.Sorted(maps.Keys(all)); !slices.Equal(got, want) {
		t.Errorf("the home holds %q; want %q", got, want)
	}
}

// program is the one so named in the table of the programs.
func (c Config) program(name string) *layout.Program {
	i := slices.IndexFunc(c.Places.Programs, func(p layout.Program) bool { return p.Name == name })
	return &c.Places.Programs[i]
}

func (c Config) command() string   { return c.program("mingos").Path }
func (c Config) installer() string { return c.program("mingos-install").Path }
func (c Config) manifest() string  { return c.program("mingos-install").Manifest }

// own is the directory that holds everything of mingos but the command.
func (c Config) own() string { return filepath.Dir(filepath.Dir(c.installer())) }

// startUpFile is the start-up file of the homes here, on Unix.
const startUpFile = ".zshrc"

// files are all the files an install puts in place.
func (c Config) files() (files []string) {
	for _, p := range c.Places.Programs {
		files = append(files, p.Files()...)
	}
	return files
}

// of is c for the installer of the release commit: the words it registers
// are its own.
func (c Config) of(commit string) Config {
	c.Places.Programs = slices.Clone(c.Places.Programs)
	for i, p := range c.Places.Programs {
		if p.Manifest != "" {
			c.Places.Programs[i].Words = []cli.Word{{Name: strings.TrimPrefix(p.Name, "mingos-"), Description: wordOf(commit)}}
		}
	}
	return c
}

func wordOf(commit string) string { return "the word of " + commit }

// rootPackage is the main package of the root, written out and not taken from the
// code under test: the commands people have installed carry it, and an installer
// that knows only another path refuses every one of them.
const rootPackage = "github.com/mingosx/mingos/root/cmd/mingos"

// releaseOf is a judged release: a root that is only its build information,
// and components that are short texts, since nothing here runs them.
func releaseOf(commit string) release.Release {
	files := map[string][]byte{"mingos": goProgram(rootPackage, commit)}
	for _, name := range []string{"mingos-install", "mingos-blue", "mingos-red", "mingos-gold", "mingos-green"} {
		files[name] = []byte(name + " of " + commit + "\n")
	}
	return release.Release{Commit: commit, Files: files}
}

// goProgram is a program of this module as Go's own reader of build
// information (debug/buildinfo) sees one, on every system: a Mach-O file of
// one segment with the section go build writes there, in the file's second
// half, so that half a program has none.
func goProgram(mainPackage, commit string) []byte {
	text := func(s string) []byte { return append(binary.AppendUvarint(nil, uint64(len(s))), s...) }
	const frame = "sixteen bytes..."
	info := slices.Concat([]byte("\xff Go buildinf:\x08\x02"), make([]byte, 16), text("go1.27.4"),
		text(frame+"path\t"+mainPackage+"\nmod\tgithub.com/mingosx/mingos\t(devel)\t\nbuild\tvcs.revision="+commit+"\n"+frame))
	const at = 1024 // where info lies, in the file and in memory
	size := uint64(len(info))
	seg := macho.Segment64{Cmd: macho.LoadCmdSegment64, Addr: at, Memsz: size, Offset: at, Filesz: size, Nsect: 1}
	sect := macho.Section64{Name: [16]byte([]byte("__go_buildinfo\x00\x00")), Addr: at, Size: size, Offset: at}
	seg.Len = uint32(binary.Size(seg) + binary.Size(sect))
	head := macho.FileHeader{Magic: macho.Magic64, Cpu: macho.CpuArm64, Type: macho.TypeExec, Ncmd: 1, Cmdsz: seg.Len}
	b := make([]byte, at, at+size)
	n := 0
	for _, part := range []any{head, uint32(0), seg, sect} {
		m, err := binary.Encode(b[n:], binary.LittleEndian, part)
		if err != nil {
			panic(err)
		}
		n += m
	}
	return append(b, info...)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// entry is one thing below a directory: what it is, and a file's content or a
// link's target.
type entry struct {
	info    fs.FileInfo
	content string
}

// same says nothing was done to it; a directory's time tells of what is in
// it, and is not looked at, nor is that of startUpFile, which an install edits.
func (e entry) same(o entry) bool {
	return e.info.Mode() == o.info.Mode() && e.content == o.content &&
		(e.info.IsDir() || e.info.Name() == startUpFile || e.info.ModTime().Equal(o.info.ModTime()))
}

// tree is dir and everything below it by its path.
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
	if maps.EqualFunc(before, after, entry.same) {
		return
	}
	for p, e := range before {
		if o, there := after[p]; !there {
			t.Errorf("%s is gone", p)
		} else if !e.same(o) {
			t.Errorf("%s was changed: %s %.80q, now %s %.80q", p, e.info.Mode(), e.content, o.info.Mode(), o.content)
		}
	}
	for p := range after {
		if _, was := before[p]; !was {
			t.Errorf("%s is there, and was not", p)
		}
	}
}
