package release

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
)

// two are the programs of the releases here.
var two = []layout.Program{
	{Name: "one", Package: "example.com/m/one"},
	{Name: "other", Package: "example.com/m/other"},
}

// file is the name of program in a release for this system, written out.
func file(program string) string {
	name := program + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// code is the error code err carries, "" for none.
func code(err error) string {
	var e *program.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「换一个字节 → 拒绝」, 怎么做「读发布 → 核指纹与构建信息」; intent
// 2026-12-18 怎么做「`FORMAT` 只写一个数（最低读者版本，现为 1）」. Oracle: a release directory of small
// files with one thing changed, the code written out by hand. FORMAT is judged
// before SHA256SUMS is read, and both before the programs, which here are not
// the expected ones: a release sound up to them is release_unexpected. Files
// for another system, and ones nobody lists, change nothing.
func TestTakeJudgesFormatThenFingerprintsThenPrograms(t *testing.T) {
	type release map[string]string // file name to content
	const upToThem = "release_unexpected"
	format := func(content string) func(release) { return func(r release) { r["FORMAT"] = content } }
	unlisted := func(name string) func(release) {
		return func(r release) {
			var kept []string
			for _, line := range strings.SplitAfter(r["SHA256SUMS"], "\n") {
				if !strings.HasSuffix(line, " "+name+"\n") {
					kept = append(kept, line)
				}
			}
			r["SHA256SUMS"] = strings.Join(kept, "")
		}
	}
	for _, r := range []struct {
		name, code     string
		listed, change func(release) // before SHA256SUMS is made of it, and after
	}{
		{"FORMAT 1", upToThem, nil, nil},
		{"FORMAT 1 without its newline", upToThem, format("1"), nil},
		{"Go programs of another module", upToThem, func(r release) { r[file("one")], r[file("other")] = goProgram(t), goProgram(t) }, nil},

		{"FORMAT 2", "release_too_new", format("2\n"), nil},
		{"FORMAT 2, SHA256SUMS unreadable", "release_too_new", format("2\n"), func(r release) { r["SHA256SUMS"] = "?" }},
		{"FORMAT empty", "release_damaged", format(""), nil},
		{"FORMAT 0", "release_damaged", format("0\n"), nil},
		{"FORMAT with a second line", "release_damaged", format("1\n2\n"), nil},
		{"no FORMAT", "release_damaged", func(r release) { delete(r, "FORMAT") }, nil},
		{"FORMAT not listed", "release_damaged", nil, unlisted("FORMAT")},

		{"SHA256SUMS cut short", "release_damaged", nil, func(r release) { r["SHA256SUMS"] = r["SHA256SUMS"][:len(r["SHA256SUMS"])/2] }},
		{"a line not of its form", "release_damaged", nil, func(r release) { r["SHA256SUMS"] += "a line\n" }},
		{"names listed twice", "release_damaged", nil, func(r release) { r["SHA256SUMS"] += r["SHA256SUMS"] }},
		{"a program changed", "release_damaged", nil, func(r release) { r[file("one")] += "." }},
		{"a program not listed", "release_damaged", nil, unlisted(file("one"))},
		{"a program listed and not there", "release_damaged", nil, func(r release) { delete(r, file("one")) }},
	} {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			files := release{"FORMAT": "1\n", file("one"): "the first", file("other"): "the second", "one_plan9_mips": "for another system"}
			if r.listed != nil {
				r.listed(files)
			}
			sums := ""
			for _, name := range slices.Sorted(maps.Keys(files)) {
				sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(files[name])), name)
			}
			files["SHA256SUMS"], files[".DS_Store"] = sums, "Finder's"
			if r.change != nil {
				r.change(files)
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Take(dir, two)
			if code(err) != r.code {
				t.Fatalf("got %v; want %s", err, r.code)
			}
			if r.code == "release_too_new" {
				var e *program.Error
				errors.As(err, &e)
				details, _ := json.Marshal(e.Details)
				var d struct{ Format, Supported int }
				if _ = json.Unmarshal(details, &d); d.Format != 2 || d.Supported != 1 {
					t.Errorf("details %s; want format 2, supported 1", details)
				}
			}
		})
	}
	if _, err := Take(filepath.Join(t.TempDir(), "gone"), two); code(err) != "no_source" {
		t.Errorf("no directory: %v; want no_source", err)
	}
}

// goProgram is this test binary: Go recorded how it was built.
func goProgram(t *testing.T) string {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「编错 → 拒绝」. Oracle: what go build records about two
// programs of one clean commit is taken; with one thing changed about either,
// or no commit recorded for both, release_unexpected; and a release that lacks
// either program too.
func TestAReleaseNotBuiltAsExpectedIsRefused(t *testing.T) {
	infos := func() []*debug.BuildInfo {
		var out []*debug.BuildInfo
		for _, p := range two {
			out = append(out, &debug.BuildInfo{Path: p.Package, Settings: []debug.BuildSetting{
				{Key: "GOOS", Value: runtime.GOOS}, {Key: "GOARCH", Value: runtime.GOARCH},
				{Key: "vcs.revision", Value: "c0ffee"}, {Key: "vcs.modified", Value: "false"},
			}})
		}
		return out
	}
	refused := func(name string, commit string, err error) {
		t.Helper()
		if code(err) != "release_unexpected" {
			t.Errorf("%s: %q, %v; want release_unexpected", name, commit, err)
		}
	}
	if commit, err := judge("", two, infos()); err != nil || commit != "c0ffee" {
		t.Errorf("as expected: %q, %v; want c0ffee", commit, err)
	}
	for i, p := range two {
		of := infos()
		of[i].Path = two[1-i].Package
		commit, err := judge("", two, of)
		refused(p.Name+" of the other's main package", commit, err)
		for n, value := range []string{"plan9", "mips", "decaf", "true"} {
			of := infos()
			of[i].Settings[n].Value = value
			commit, err := judge("", two, of)
			refused(p.Name+" with "+of[i].Settings[n].Key+" "+value, commit, err)
		}

		dir := t.TempDir()
		there := two[1-i].Name
		for name, content := range map[string]string{"FORMAT": "1\n", file(there): goProgram(t),
			"SHA256SUMS": fmt.Sprintf("%x  FORMAT\n%x  %s\n", sha256.Sum256([]byte("1\n")), sha256.Sum256([]byte(goProgram(t))), file(there))} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, err = Take(dir, []layout.Program{two[i]})
		refused("a release without "+p.Name, "", err)
	}
	unknown := infos()
	for _, info := range unknown {
		info.Settings = info.Settings[:2]
	}
	commit, err := judge("", two, unknown)
	refused("built without version control", commit, err)
}
