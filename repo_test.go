package mingos

// The repository's own checks (intent 2026-12-26「拆两台自造工具」怎么做「仓库根的测试留四条」):
// nothing private in a tracked file; the merge queue's machines and the gate
// that waits for them; the same install and uninstall lines in every text
// that gives them; every test package goes through shared/testseal. Each
// judge is one function, run first on samples it must report, then on the
// real files.

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(file)
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "HOME="+t.TempDir())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", args[0], err, stderr.Bytes())
	}
	return string(out)
}

// homePath is an absolute path into someone's home directory: /Users/<name>
// or /home/<name> (not the bare "/Users/" a text may mention), or a
// drive's \Users\<name>.
var homePath = regexp.MustCompile(`(^|[^A-Za-z0-9._-])/(Users|home)/[A-Za-z0-9._-]+|[A-Za-z]:(\\\\|\\)Users(\\\\|\\)[A-Za-z0-9._-]+`)

// mark is one private thing in a text: the line it stands on, and what it is.
type mark struct {
	line int
	what string
}

// marks judges one text of the tracked file at path — its content, or that
// path itself, both public and judged alike: the words of the list, letter
// case ignored (a " !docs" word is allowed below the top-level docs/), and a
// path into a home directory, allowed in a Go test.
func marks(path string, text []byte, words []word) (found []mark) {
	add := func(before []byte, what string) {
		found = append(found, mark{1 + bytes.Count(before, []byte("\n")), what})
	}
	lower := bytes.ToLower(text)
	for _, w := range words {
		if w.DocsExempt && strings.HasPrefix(path, "docs/") {
			continue
		}
		if at := bytes.Index(lower, []byte(w.Text)); at >= 0 {
			add(lower[:at], fmt.Sprintf("the word on line %d of the list", w.Line))
		}
	}
	if at := homePath.FindIndex(text); at != nil && !strings.HasSuffix(path, "_test.go") {
		add(text[:at[1]], "a path into a home directory")
	}
	return found
}

// private lists what the tracked files paths hold that must not be public.
// A report says where, never what: no word, and never the path of a file
// whose path holds something, whatever else is wrong with that file.
func private(paths []string, read func(path string) ([]byte, error), words []word) (found []string) {
	for n, path := range paths {
		name := path
		inPath := marks(path, []byte(path), words)
		if len(inPath) > 0 {
			name = fmt.Sprintf("file %d of git ls-files", n+1)
		}
		for _, m := range inPath {
			found = append(found, name+": its path holds "+m.what)
		}
		content, err := read(path)
		if err != nil { // its text repeats the path
			found = append(found, name+": cannot be read (deleted, and that not committed?)")
		}
		for _, m := range marks(path, content, words) {
			found = append(found, fmt.Sprintf("%s: line %d holds %s", name, m.line, m.what))
		}
	}
	return found
}

// tracked lists the files git tracks in the repository at root, committed
// or only added, and reads one of them as it is in the working tree: of a
// symbolic link, the target it names, which is what git keeps of it.
func tracked(t *testing.T, root string) (paths []string, read func(path string) ([]byte, error)) {
	t.Helper()
	paths = strings.Split(strings.TrimSuffix(git(t, root, "ls-files", "-z"), "\x00"), "\x00")
	return paths, func(path string) ([]byte, error) {
		p := filepath.Join(root, filepath.FromSlash(path))
		if target, err := os.Readlink(p); err == nil {
			return []byte(target), nil
		}
		return os.ReadFile(p)
	}
}

// Intent 测什么「『私有字样进不了公开仓』：常驻，受管文件的内容或路径里有词、`*_test.go` 之外有这种路径 → 红，
// 报在哪、不报词」; 「没给词表 → 退非 0」 stands on this test being skipped
// without the list (.github/test.sh is red on a skip); 怎么做「编完把文件放进签出目录、
// `git add`，点名跑扫词那条测试」 stands on a file added and not committed
// being read, programs included.
// Oracle: one table of texts written by hand with made-up words, each put
// once into a file's content and once into a file's path, with one answer
// for both; then a file with something wrong in every place, whose path no
// report may give; then what is read, in a scratch repository. Then the
// real files. The real words come from the private list named by
// MINGOS_FORBIDDEN_WORDS_FILE, outside this public repository; without it
// the home directories are judged all the same.
func TestNoTrackedFileContainsForbiddenWords(t *testing.T) {
	made := []word{{Text: "zorblax", Line: 1}, {Text: "quuxfrob", Line: 2, DocsExempt: true}, {Text: "造词", Line: 3}}
	const (
		zorblax  = "the word on line 1 of the list"
		quuxfrob = "the word on line 2 of the list"
		chinese  = "the word on line 3 of the list"
		home     = "a path into a home directory"
	)
	for _, r := range []struct {
		dir, ext, text string
		what           string // "" for nothing
		line           int
		contentOnly    bool // the text cannot stand in one name of a path
	}{
		{"", ".md", "nothing to see", "", 0, false},
		{"", ".md", "zorblax", zorblax, 1, false},
		{"", ".go", "x ZORBLAX@example.invalid", zorblax, 1, false},
		{"", ".go", "package x\n\n// Zorblax", zorblax, 3, true},
		{"", "_test.go", "zorblax", zorblax, 1, false},
		{"", ".md", "QuuxFrob", quuxfrob, 1, false},
		{"docs/", ".md", "QuuxFrob", "", 0, false},
		{"docs/", ".md", "Zorblax", zorblax, 1, false},
		{"docs/", ".md", "quuxfrob, then 造词", chinese, 1, false},
		{"f/docs/", ".md", "quuxfrob", quuxfrob, 1, false},
		{"", ".md", "写着造词的", chinese, 1, false},
		{"", "", "\x7fELF\x00\xe4\xff造词\x00\xe9", chinese, 1, true},
		{"", ".md", "`/Users/` and `/home/` name nobody, nor does $HOME/.local/bin", "", 0, true},
		{"", ".md", "/home/someone", home, 1, true},
		{"", ".md", "clean\n/home/someone/x", home, 2, true},
		{"", ".md", "clean\nroot: /Users/someone/.local/bin", home, 2, true},
		{"docs/", ".md", "in /Users/someone", home, 1, true},
		{"", ".go", "in /Users/someone", home, 1, true},
		{"", ".txt", `C:\Users\someone\AppData`, home, 1, false},
		{"", ".json", `"C:\\Users\\someone\\AppData"`, home, 1, false},
		{"", "_test.go", "in /Users/someone/.local/bin", "", 0, true},
		{"", "_test.go", `C:\Users\someone\AppData`, "", 0, false},
	} {
		if r.contentOnly != strings.ContainsAny(r.text, "/\n\x00") {
			t.Fatalf("%q: a text without a slash, a newline or a zero byte is put into a path too, and no other is", r.text)
		}
		check := func(where, path, content, want string) {
			t.Helper()
			got := private([]string{"clean.md", path}, func(p string) ([]byte, error) {
				return []byte(map[string]string{path: content}[p]), nil
			}, made)
			if r.what == "" && len(got) != 0 || r.what != "" && !slices.Equal(got, []string{want + r.what}) {
				t.Errorf("%q in the %s of a file %s…%s: reported %q; want %q", r.text, where, r.dir, r.ext, got, r.what)
			}
		}
		check("content", r.dir+"x"+r.ext, r.text, fmt.Sprintf("%sx%s: line %d holds ", r.dir, r.ext, r.line))
		if !r.contentOnly {
			check("path", r.dir+r.text+"/x"+r.ext, "clean", "file 2 of git ls-files: its path holds ")
		}
	}

	scratch := t.TempDir()
	git(t, scratch, "init", "-q")
	write := func(path, content string) {
		p := filepath.Join(scratch, filepath.FromSlash(path))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	write("a file added.md", "a zorblax")
	write("clean.md", "clean")
	write("d-ZORBLAX/gone.md", "clean")
	write("d-ZORBLAX/x.md", "a zorblax\nin /Users/someone\n")
	// A link to a file that is there and clean, under a name that is not:
	// git keeps the name, not the file.
	if runtime.GOOS != "windows" { // making a link takes a right of its own there
		if err := os.Symlink("untracked-zorblax.md", filepath.Join(scratch, "e-link")); err != nil {
			t.Fatal(err)
		}
	} else {
		write("e-link", "untracked-zorblax.md")
	}
	git(t, scratch, "add", ".")
	write("untracked.md", "a zorblax")
	write("untracked-zorblax.md", "clean")
	if err := os.Remove(filepath.Join(scratch, "d-ZORBLAX", "gone.md")); err != nil {
		t.Fatal(err)
	}
	paths, read := tracked(t, scratch)
	if got, want := private(paths, read, made), []string{
		"a file added.md: line 1 holds " + zorblax,
		"file 3 of git ls-files: its path holds " + zorblax,
		"file 3 of git ls-files: cannot be read (deleted, and that not committed?)",
		"file 4 of git ls-files: its path holds " + zorblax,
		"file 4 of git ls-files: line 1 holds " + zorblax,
		"file 4 of git ls-files: line 2 holds " + home,
		"e-link: line 1 holds " + zorblax,
	}; !slices.Equal(got, want) {
		t.Errorf("the scratch repository gives\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}

	var words []word
	list := os.Getenv(testseal.WordsVar)
	if list != "" {
		var err error
		if words, err = loadWords(list); err != nil {
			t.Fatalf("the word list %s names cannot be used: %v", testseal.WordsVar, err)
		}
	}
	paths, read = tracked(t, repoRoot(t))
	for _, f := range private(paths, read, words) {
		t.Error(f)
	}
	t.Logf("read %d tracked files for %d words and for paths into a home directory", len(paths), len(words))
	if list == "" {
		t.Skipf("%s is not set: no word was looked for", testseal.WordsVar)
	}
}

// ciProblems says what the workflow text ci breaks of: the job test runs on
// the four machines, all of them, the job gate runs whatever became of it
// and waits for it, and nothing red is reported as a success
// (continue-on-error). The text is read as this repository writes it: the
// list of machines, alone in its matrix, right before the runs-on that
// takes them; written any other way it is reported.
func ciProblems(ci string) []string {
	jobs, id := map[string][]string{}, ""
	key := regexp.MustCompile(`^  ([A-Za-z0-9_-]+):$`)
	_, body, _ := strings.Cut(ci, "\njobs:\n")
	for line := range strings.SplitSeq(body, "\n") {
		if m := key.FindStringSubmatch(line); m != nil {
			id = m[1]
		} else {
			jobs[id] = append(jobs[id], line)
		}
	}
	var p []string
	var machines []string
	if m := regexp.MustCompile(`\n      matrix:\n        os: \[(.*)\]\n    runs-on: \$\{\{ matrix\.os \}\}\n`).FindStringSubmatch(strings.Join(jobs["test"], "\n")); m != nil {
		machines = strings.Split(m[1], ", ")
	}
	slices.Sort(machines)
	if want := []string{"macos-15", "ubuntu-24.04", "ubuntu-24.04-arm", "windows-2025"}; !slices.Equal(machines, want) {
		p = append(p, fmt.Sprintf("the job test runs on %q, not on %q", machines, want))
	}
	if !slices.Contains(jobs["gate"], "    if: always()") {
		p = append(p, "the job gate has no `if: always()`: skipped after a red test job, it counts as passed")
	}
	if !slices.Contains(jobs["gate"], "    needs: [test]") {
		p = append(p, "the job gate has no `needs: [test]`: it does not wait for the tests")
	}
	if regexp.MustCompile(`(?m)^[^#]*continue-on-error`).MatchString(ci) {
		p = append(p, "continue-on-error: what fails under it is reported as a success")
	}
	return p
}

// Intent 测什么「『不进主干』：常驻，`ci.yml` 少一台、`gate` 少 `if: always()` 或不等测试作业 → 红」; 他要什么
// 「合并队列四台：macOS 15、Linux x64、Linux arm64、Windows，照旧由 `gate` 放行」「macOS、Linux、
// Windows 任何一个红，就不进主干」.
// Oracle: the four machines and the gate's two lines written out. A
// workflow written by hand passes; without any one of them it is reported,
// and so is one where the line stands in a comment, on a step, or in
// another job, one that lists a machine and leaves it out, one that runs
// all four on one system, and one where a red job counts as a success. What the gate then answers is not judged here: its job did
// not change, and it was red on real runs.
func TestTheMergeQueueRunsOnFourMachinesAndTheGateWaitsForThem(t *testing.T) {
	good := "name: ci\n\njobs:\n  test:\n    strategy:\n      matrix:\n        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]\n    runs-on: ${{ matrix.os }}\n\n" +
		"  gate:\n    needs: [test]\n    if: always()\n    steps:\n      - run: exit 0\n"
	if p := ciProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses a right workflow: %q", p)
	}
	for _, bad := range [][2]string{
		{"macos-15, ", ""}, {"ubuntu-24.04, ", ""}, {"ubuntu-24.04-arm, ", ""}, {", windows-2025", ""}, {"macos-15", "macos-26"},
		{"        os: [", "        # os: ["},
		{"windows-2025]\n", "windows-2025]\n        exclude:\n          - os: windows-2025\n"}, {"        os: [", "        exclude:\n          - os: windows-2025\n        os: ["},
		{"${{ matrix.os }}", "ubuntu-24.04"},
		{"${{ matrix.os }}\n", "${{ matrix.os }}\n    continue-on-error: true\n"}, {"      - run: exit 0\n", "      - run: exit 0\n        continue-on-error: true\n"},
		{"    if: always()\n", ""}, {"    if: always()\n", "    # if: always()\n"}, {"always()", "success()"},
		{"    if: always()\n    steps:\n      - run: exit 0\n", "    steps:\n      - run: exit 0\n        if: always()\n"},
		{"    needs: [test]\n", ""}, {"[test]", "[]"}, {"    needs: [test]\n    if: always()\n", "  other:\n    needs: [test]\n    if: always()\n"},
	} {
		broken := strings.Replace(good, bad[0], bad[1], 1)
		if broken == good {
			t.Fatalf("%q is not in the sample", bad[0])
		}
		if p := ciProblems(broken); len(p) == 0 {
			t.Errorf("the judge accepts a workflow with %q in place of %q", bad[1], bad[0])
		}
	}
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ciProblems(string(data)) {
		t.Errorf(".github/workflows/ci.yml: %s", p)
	}
}

// installLines are the four one-line commands, written out from intent
// 2026-12-26「安装链重做」他要什么: install on macOS and Linux, on Windows,
// uninstall on macOS and Linux, on Windows.
var installLines = []string{
	"curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh",
	"irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex",
	"curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh",
	"irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex",
}

// installLineProblems judges one text: it holds each of the four lines as
// they are, and with those taken out no other address of the repository's
// raw files or of a release's files is left — a second way to install or
// uninstall, or one of the lines spelled differently.
func installLineProblems(text string) []string {
	var p []string
	rest := text
	for _, l := range installLines {
		if !strings.Contains(text, l) {
			p = append(p, fmt.Sprintf("does not hold %q", l))
		}
		rest = strings.ReplaceAll(rest, l, "")
	}
	for _, addr := range []string{"raw.githubusercontent.com/mingosx/mingos", "releases/latest/download"} {
		if strings.Contains(rest, addr) {
			p = append(p, fmt.Sprintf("holds %s outside the four lines", addr))
		}
	}
	return p
}

// Intent 测什么「『两份 README 与 skill』：常驻，三处装卸行有一处不同 → 红」; intent 2026-12-26
// 「安装链重做」测什么「两份 README 与 skill 里的安装、卸载各行逐字相同」.
// Oracle: the intent's own lines, character for character, in each of the
// three texts; what stands around them (wording, headings, the links
// between the languages) is not judged. Controls: a text holding the four
// passes; one without a line, one with a line spelled another way beside
// it, and one with a download address of its own are reported.
func TestBothReadmesAndTheSkillGiveTheSameInstallAndUninstallLines(t *testing.T) {
	good := "# x\n\n```sh\n" + installLines[0] + "\n```\n\n`" + installLines[1] + "`\n\n" + installLines[2] + "\n" + installLines[3] + "\n"
	if p := installLineProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses a text with the four lines: %q", p)
	}
	for _, l := range installLines {
		if p := installLineProblems(strings.Replace(good, l, "", 1)); len(p) == 0 {
			t.Errorf("the judge accepts a text without %q", l)
		}
	}
	for _, more := range []string{
		"curl -sSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | bash",
		"curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS",
	} {
		if p := installLineProblems(good + more + "\n"); len(p) == 0 {
			t.Errorf("the judge accepts %q beside the four lines", more)
		}
	}
	for _, f := range []string{"README.md", "README.zh-CN.md", "plugins/luban/skills/mingos/SKILL.md"} {
		data, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(f)))
		if err != nil {
			t.Error(err)
			continue
		}
		for _, p := range installLineProblems(string(data)) {
			t.Errorf("%s %s", f, p)
		}
	}
}

// Intent 2026-12-19 测什么「AI 一律用完整路径调 mingos」. Oracle: the root's two places, as
// install/internal/layout's tests write them out, spelled the way each
// system's shell reads them.
func TestTheSkillGivesTheRootsPlaces(t *testing.T) {
	skill, err := os.ReadFile("plugins/luban/skills/mingos/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, place := range []string{`"$HOME/.local/bin/mingos" --version`, `& "$env:LOCALAPPDATA\Programs\mingos\mingos.exe" --version`} {
		if !strings.Contains(string(skill), place) {
			t.Errorf("the skill does not run %s", place)
		}
	}
}

// systems are what mingos is released for; a test package is built of
// other files on each.
var systems = []string{"darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"}

// testPackages lists the directories below root whose tests go test ./...
// runs on some system, and which of them run there unsealed. The files of
// a package on a system are chosen by go/build, as the go command does.
func testPackages(t *testing.T, root string) (dirs, unsealed []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if n := d.Name(); dir != root && (n[0] == '.' || n[0] == '_' || n == "testdata") {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(root, dir)
		rel = filepath.ToSlash(rel)
		for _, system := range systems {
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, _ = strings.Cut(system, "/")
			p, err := ctx.ImportDir(dir, 0)
			var none *build.NoGoError
			if err != nil && !errors.As(err, &none) {
				return err
			}
			tests := slices.Concat(p.TestGoFiles, p.XTestGoFiles)
			if len(tests) == 0 {
				continue
			}
			if !slices.Contains(dirs, rel) {
				dirs = append(dirs, rel)
			}
			if !slices.ContainsFunc(tests, func(f string) bool { return seals(t, filepath.Join(dir, f)) }) {
				unsealed = append(unsealed, rel+" on "+system)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs, unsealed
}

// seals is whether the Go file at path holds a TestMain that begins by
// handing the tests to shared/testseal.
func seals(t *testing.T, path string) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool {
		return i.Name == nil && i.Path.Value == `"github.com/mingosx/mingos/shared/testseal"`
	}) {
		return false
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "TestMain" || len(fn.Body.List) == 0 {
			continue
		}
		switch s := fn.Body.List[0].(type) {
		case *ast.ExprStmt:
			return types.ExprString(s.X) == "testseal.Main(m)"
		case *ast.AssignStmt:
			return types.ExprString(s.Rhs[0]) == "testseal.Run(m, testseal.Seal)"
		}
	}
	return false
}

// Intent 测什么「『测试不碰真家目录』：常驻，新增一个没经 `testseal` 的测试包 → 红」. go test runs a
// package that forgot the seal like any other, with the real home in reach.
// Oracle: a module of packages written by hand — two sealed the two ways
// this repository writes it, the others each missing the seal in one way —
// and the ones that must be reported, by system; then this module.
func TestEveryTestPackageGoesThroughTheSeal(t *testing.T) {
	const (
		seal = "import (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/mingosx/mingos/shared/testseal\"\n)\n\n"
		main = seal + "func TestMain(m *testing.M) { testseal.Main(m) }\n"
		one  = "import \"testing\"\n\nfunc TestOne(t *testing.T) {}\n"
	)
	scratch := t.TempDir()
	for path, content := range map[string]string{
		"sealed/main_test.go":         "package sealed\n\n" + main,
		"sealed/one_test.go":          "package sealed\n\n" + one,
		"tidies/main_test.go":         "package tidies\n\n" + seal + "func TestMain(m *testing.M) {\n\tcode := testseal.Run(m, testseal.Seal)\n\tos.Exit(code)\n}\n",
		"forgot/one_test.go":          "package forgot\n\n" + one,
		"below/deeper/x_test.go":      "package deeper_test\n\n" + one,
		"own/main_test.go":            "package own\n\n" + seal + "// testseal.Main(m) would do\nfunc TestMain(m *testing.M) { os.Exit(m.Run()) }\n",
		"late/main_test.go":           "package late\n\n" + seal + "func TestMain(m *testing.M) {\n\t_ = os.Mkdir(\"x\", 0o755)\n\ttestseal.Main(m)\n}\n",
		"other/main_test.go":          "package other\n\n" + strings.Replace(main, "mingosx/mingos/shared", "someone/else", 1),
		"half/main_test.go":           "//go:build unix\n\npackage half\n\n" + main,
		"half/one_test.go":            "package half\n\n" + one,
		"unix/main_test.go":           "//go:build unix\n\npackage unix\n\n" + main,
		"nottests/x.go":               "package nottests\n",
		"sealed/testdata/x/x_test.go": "package x\n\n" + one,
	} {
		p := filepath.Join(scratch, filepath.FromSlash(path))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"half on windows/amd64"}
	for _, dir := range []string{"below/deeper", "forgot", "late", "other", "own"} {
		for _, system := range systems {
			want = append(want, dir+" on "+system)
		}
	}
	_, got := testPackages(t, scratch)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("of the samples, unsealed: %q\nwant %q", got, want)
	}

	dirs, unsealed := testPackages(t, repoRoot(t))
	if !slices.Contains(dirs, ".") || !slices.Contains(dirs, "install/cmd/mingos-install") {
		t.Fatalf("test packages found: %q; this one and the installer's are missing", dirs)
	}
	for _, p := range unsealed {
		t.Errorf("%s: its tests do not go through shared/testseal: give it func TestMain(m *testing.M) { testseal.Main(m) }", p)
	}
}
