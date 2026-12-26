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

var programs = []layout.Program{
	{Name: "one", Package: "example.com/m/one"},
	{Name: "two", Package: "example.com/m/two"},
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
// before SHA256SUMS is read, and both before the programs, which here are no
// Go programs: a release sound up to them is release_unexpected, saying so.
func TestTakeJudgesFormatThenFingerprintsThenPrograms(t *testing.T) {
	type release map[string]string // file name to content; SHA256SUMS is made of it
	const good = "release_unexpected"
	format := func(content string) func(release) { return func(r release) { r["FORMAT"] = content } }
	for _, r := range []struct {
		name, code string
		edit       func(release)            // before SHA256SUMS is made
		sums       func(sums string) string // after
	}{
		{"FORMAT 1", good, nil, nil},
		{"FORMAT 1 without its newline", good, format("1"), nil},
		{"programs of another module", good, func(r release) { r[file("one")], r[file("two")] = goProgram(t), goProgram(t) }, nil},

		{"FORMAT 2", "release_too_new", format("2\n"), nil},
		{"FORMAT 2, SHA256SUMS unreadable", "release_too_new", format("2\n"), func(string) string { return "?" }},
		{"FORMAT empty", "release_damaged", format(""), nil},
		{"FORMAT 0", "release_damaged", format("0\n"), nil},
		{"FORMAT 01", "release_damaged", format("01\n"), nil},
		{"FORMAT with a Windows line end", "release_damaged", format("1\r\n"), nil},
		{"FORMAT with a second line", "release_damaged", format("1\n2\n"), nil},
		{"no FORMAT", "release_damaged", func(r release) { delete(r, "FORMAT") }, nil},
		{"FORMAT not listed", "release_damaged", nil, func(s string) string { return dropLine(s, "FORMAT") }},

		{"SHA256SUMS cut short", "release_damaged", nil, func(s string) string { return s[:len(s)/2] }},
		{"a line not of its form", "release_damaged", nil, func(s string) string { return s + "a line\n" }},
		{"a name listed twice", "release_damaged", nil, func(s string) string { return s + s }},
		{"a program changed", "release_damaged", nil, func(s string) string {
			return strings.Replace(s, fmt.Sprintf("%x", sha256.Sum256([]byte("the first"))), strings.Repeat("0", 64), 1)
		}},
		{"a program not listed", "release_damaged", nil, func(s string) string { return dropLine(s, file("two")) }},
		{"a program listed and not there", "release_damaged", nil, func(s string) string { return s }},
		{"no program for this system", good, func(r release) { delete(r, file("two")) }, nil},
	} {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			files := release{"FORMAT": "1\n", file("one"): "the first", file("two"): "the second", "one_plan9_mips": "for another system"}
			if r.edit != nil {
				r.edit(files)
			}
			sums := ""
			for _, name := range slices.Sorted(maps.Keys(files)) {
				sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(files[name])), name)
			}
			if r.sums != nil {
				sums = r.sums(sums)
			}
			files["SHA256SUMS"] = sums
			if r.name == "a program listed and not there" {
				delete(files, file("two"))
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Take(dir, programs)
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
	if _, err := Take(filepath.Join(t.TempDir(), "gone"), programs); code(err) != "no_source" {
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

func dropLine(sums, name string) string {
	var kept []string
	for _, line := range strings.SplitAfter(sums, "\n") {
		if !strings.HasSuffix(line, " "+name+"\n") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「编错 → 拒绝」. Oracle: what go build records about two
// programs of one clean commit is taken; with one thing about the second
// changed, release_unexpected.
func TestBuildsNotAsExpectedAreRefused(t *testing.T) {
	infos := func(about ...string) []*debug.BuildInfo { // about the second program: path or setting, value
		var out []*debug.BuildInfo
		for _, p := range programs {
			out = append(out, &debug.BuildInfo{Path: p.Package, Settings: []debug.BuildSetting{
				{Key: "GOOS", Value: runtime.GOOS}, {Key: "GOARCH", Value: runtime.GOARCH},
				{Key: "vcs.revision", Value: "c0ffee"}, {Key: "vcs.modified", Value: "false"},
			}})
		}
		for i := 0; i < len(about); i += 2 {
			if about[i] == "path" {
				out[1].Path = about[i+1]
			}
			for j, s := range out[1].Settings {
				if s.Key == about[i] {
					out[1].Settings[j].Value = about[i+1]
				}
			}
		}
		return out
	}
	if commit, err := judge("", programs, infos()); err != nil || commit != "c0ffee" {
		t.Errorf("as expected: %q, %v; want c0ffee", commit, err)
	}
	for _, about := range [][]string{
		{"path", "example.com/m/one"}, {"GOOS", "plan9"}, {"GOARCH", "mips"}, {"vcs.modified", "true"}, {"vcs.revision", "decaf"},
		{"vcs.revision", "", "vcs.modified", ""}, // built without version control
	} {
		t.Run(strings.Join(about, " "), func(t *testing.T) {
			if commit, err := judge("", programs, infos(about...)); code(err) != "release_unexpected" {
				t.Errorf("got %q, %v; want release_unexpected", commit, err)
			}
		})
	}
}
