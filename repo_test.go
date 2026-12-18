package mingos

// Repository-level checks: the public-repo discipline, the documents the
// intent asks for alongside the entry, and the "compile only" promise for
// Windows and Linux.

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
	wordlist "github.com/mingosx/mingos/shared/words"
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

func toolPath(name string, fallbacks ...string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, f := range fallbacks {
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	return name
}

func goTool() string {
	return toolPath("go", filepath.Join(runtime.GOROOT(), "bin", "go"))
}

// The words this public repository must not hold — what points to him, the
// other studio's name, the old series — live in a private list outside the
// repository ([裁] 2026-12-15 06:16); the entry hands its path to the test
// through wordsFileVar. This file holds only the scanning, and made-up words
// for its controls. The list's format is read in one place, shared/words
// (intent 2026-12-18 ②「私有词表两处解析收成一处」), which the release tool reads it
// with too; its tests are there.
const wordsFileVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// scanTracked judges one tracked file: its path and its content, both
// public in the repository (review r2 L3). It returns the indexes (in
// words) of the words found.
func scanTracked(words []wordlist.Word, path string, content []byte) []int {
	hits := scanForForbidden(words, path, content)
	for _, h := range scanForForbidden(words, path, []byte(path)) {
		if !slices.Contains(hits, h) {
			hits = append(hits, h)
		}
	}
	slices.Sort(hits)
	return hits
}

// scanForForbidden is the single judging function used both for the real
// tracked files and for the controls below.
func scanForForbidden(words []wordlist.Word, path string, content []byte) []int {
	lower := bytes.ToLower(content)
	inDocs := strings.HasPrefix(filepath.ToSlash(path), "docs/")
	var hits []int
	for i, f := range words {
		if f.DocsExempt && inDocs {
			continue
		}
		if bytes.Contains(lower, []byte(f.Text)) {
			hits = append(hits, i)
		}
	}
	return hits
}

// reportName is how a report names tracked file number n (from 0) of git
// ls-files: by its path, unless the path holds any word of the list — then
// by its number only, in every report about that file (review r15 中2, r16
// 中1).
func reportName(words []wordlist.Word, n int, path string) string {
	if len(scanForForbidden(words, path, []byte(path))) > 0 {
		return fmt.Sprintf("number %d of git ls-files (path withheld)", n+1)
	}
	return path
}

// scanSampleWords are the made-up words of the scan's controls, written out
// as the list "zorblax\nquuxfrob !docs\n" reads (shared/words checks that
// reading), so the controls stand on the scan alone.
var scanSampleWords = []wordlist.Word{{Text: "zorblax", Line: 1}, {Text: "quuxfrob", Line: 2, DocsExempt: true}}

// Oracle for reportName (review r16 中1): with made-up words, a path holding
// one where it counts is never shown; a clean path is, and so is a docs/
// path holding only a !docs word (that is allowed there, as public as ever).
func TestAReportNeverShowsAPathHoldingAWord(t *testing.T) {
	words := scanSampleWords
	for _, path := range []string{"root/zorblax/x.go", "root/quuxfrob.go", "docs/zorblax.md", "ROOT/ZORBLAX.go"} {
		if got := reportName(words, 4, path); strings.Contains(strings.ToLower(got), "zorblax") || strings.Contains(strings.ToLower(got), "quuxfrob") || !strings.Contains(got, "5") {
			t.Errorf("reportName(%s) = %q; want the file's number (5) and no path", path, got)
		}
	}
	for _, path := range []string{"root/clean.go", "docs/quuxfrob.md"} {
		if got := reportName(words, 0, path); got != path {
			t.Errorf("reportName(%s) = %q; want the path", path, got)
		}
	}
}

// The scan's rules, on made-up words (one checked everywhere, one marked
// !docs): intent「字样门同时认旧系列、能指到他本人的字样与另一家工作室的名字」with [裁] 01:30
// ③ (the !docs words are not checked under the top-level docs/, the others
// are) and the earlier reviews (case ignored; the path counts as much as
// the content; only the top-level docs/ is history). Oracle: the indexes
// each sample must hit, written out by hand.
func TestForbiddenWordScanRules(t *testing.T) {
	words := scanSampleWords
	sample := []byte("x ZORBLAX@example.invalid and QuuxFrob there")
	rows := []struct {
		name    string
		path    string
		content []byte
		want    []int
	}{
		{"outside docs/ both words are found, case ignored", "root/cmd/mingos/main.go", sample, []int{0, 1}},
		{"under docs/ only the word checked everywhere", "docs/intents/x.md", sample, []int{0}},
		{"a directory called docs deeper down is not history", "root/docs/x.md", sample, []int{0, 1}},
		{"a word in the path alone is found", "root/x-zorblax.go", []byte("clean"), []int{0}},
		{"a !docs word in a path outside docs/ is found", "root/quuxfrob/x.go", []byte("clean"), []int{1}},
		{"a clean file", "root/cmd/mingos/main.go", []byte("nothing to see"), nil},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := scanTracked(words, r.path, r.content); !slices.Equal(got, r.want) {
				t.Errorf("scanTracked(%s) = %v; want %v", r.path, got, r.want)
			}
		})
	}
}

// Intent:「代码、文档、报错、测试样本里不出现能指到他本人的字样」——「仓里任何受版本控制的
// 文件（意图页也算）都不含能指到他本人的字样与另一家工作室的名字」; this intent:「字样门同时认
// 旧系列、能指到他本人的字样与另一家工作室的名字」(第一批门「不认识旧系列」); [裁] 2026-12-15
// 06:16: the real words come from the private list whose path the entry
// hands over in MINGOS_FORBIDDEN_WORDS_FILE. The test is behind a switch
// (declared below): without the variable the entry does not select it and
// lists it. Given but unusable (see shared/words.Load), the repository cannot be
// judged and the test skips — the entry records it as not processed.
// Oracle: git's own list of tracked files (working-tree content), judged by
// the rules checked above. A hit names the word's line in the list, never
// the word; a hit in a path withholds the path too.
//
//mingos:tier 2
//mingos:switch MINGOS_FORBIDDEN_WORDS_FILE
func TestNoTrackedFileContainsForbiddenWords(t *testing.T) {
	path := os.Getenv(wordsFileVar)
	if path == "" {
		t.Skip(wordsFileVar + " is not set: the private word list is not here, so the repository cannot be judged")
	}
	words, err := wordlist.Load(path)
	if err != nil {
		t.Skip("the word list named by " + wordsFileVar + " cannot be used: " + err.Error())
	}

	root := repoRoot(t)
	cmd := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "ls-files", "-z")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(files) < 2 {
		t.Fatalf("git ls-files listed %d file(s); expected the whole repository", len(files))
	}
	t.Logf("scanned %d tracked files for %d words", len(files), len(words))
	for n, f := range files {
		name := reportName(words, n, f)
		data, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			// The error's own text repeats the path: only its kind is told.
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			t.Errorf("read tracked file %s: %v", name, err)
			continue
		}
		for _, h := range scanTracked(words, f, data) {
			t.Errorf("tracked file %s holds, in its path or content, the word on line %d of the list", name, words[h].Line)
		}
	}
}

// rwMarker is the list's marker, built at run time so that this file's own
// detector does not spell it.
var rwMarker = strings.Join([]string{"!", "docs"}, "")

// rwFoldString is the value of a string expression made of literals only —
// a literal, or literals joined by + (" !"+"docs" spells the marker as well
// as " !docs" does); ok is false for anything else.
func rwFoldString(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(x.Value)
		return v, err == nil
	case *ast.ParenExpr:
		return rwFoldString(x.X)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, ok := rwFoldString(x.X)
		if !ok {
			return "", false
		}
		r, ok := rwFoldString(x.Y)
		return l + r, ok
	}
	return "", false
}

// rwDocsMarkerLiterals lists the string expressions of the Go source src
// that are the list's marker, " !docs" (or "!docs"), alone — what a parse of
// the list's format must spell to cut it off a word — written as one
// literal or as literals joined by +. Text describing the format (a help
// sentence naming the marker), a sample list holding it after a word, and
// comments do not count. Marker text built at run time from pieces
// (strings.Join, a byte slice) is out of its reach.
func rwDocsMarkerLiterals(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		switch e.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
		default:
			return true
		}
		if v, ok := rwFoldString(e); ok {
			if strings.TrimSpace(v) == rwMarker {
				found = append(found, strconv.Quote(v))
			}
			return false // the parts of a folded string are not counted again
		}
		return true
	})
	return found, nil
}

// rwImports lists the import paths of the Go source src.
func rwImports(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		out = append(out, p)
	}
	return out, nil
}

// rwWordsPackage is the one parse of the list.
const rwWordsPackage = "github.com/mingosx/mingos/shared/words"

// Intent 2026-12-18 ②「私有词表两处解析收成一处」; 测什么「同一份词表样本，测试侧与工具侧读出
// 相同，代码里只剩一处解析」: with one parse, the repository's scan and the
// release tool read any list alike. The two sides (review r1 M6): the test
// side is this package's scan (repo_test.go), the tool side the release
// tool. Oracle, three facts: (1) the marker " !docs" that every parse of the
// format must spell — in every Go file of the module, test files included,
// outside shared/words/ and testdata/, no string expression is the marker
// alone; (2) repo_test.go imports shared/words; (3) a non-test Go file of
// tools/mingos-release imports shared/words. First the finders on sources
// written by hand: the marker as a constant, as an argument of a suffix cut
// in a test file, as two literals joined by +, is found; a comment, a help
// sentence, a sample list holding it after a word, are not; the imports of
// a file are read as written.
//
// What it keeps, and what it does not (review r2 M3, the same check reported
// a second time): it keeps a later edit from parsing the list again by slip —
// a second parse written the plain way spells the marker and lacks the
// import. It does not keep out a parse built to slip past it: the marker
// assembled at run time from pieces or from named constants, an import that
// is only blank. That is deliberate, not what this check is for; code review
// reads the tool's word-list code.
func TestTheWordListFormatIsParsedInOnePlace(t *testing.T) {
	marker := " " + rwMarker
	for name, src := range map[string]string{
		"a constant":                           "package a\n\nconst m = " + strconv.Quote(marker) + "\n",
		"a suffix cut in a test file":          "package a\n\nimport \"strings\"\n\nfunc parse(line string) (string, bool) { return strings.CutSuffix(line, " + strconv.Quote(marker) + ") }\n",
		"two literals joined by +":             "package a\n\nconst m = \" !\" + \"docs\"\n",
		"the marker without its leading space": "package a\n\nvar m = []byte(" + strconv.Quote(rwMarker) + ")\n",
	} {
		if got, err := rwDocsMarkerLiterals("x_test.go", []byte(src)); err != nil || len(got) != 1 {
			t.Errorf("control (%s): %q gave %q, %v; want the marker found once", name, src, got, err)
		}
	}
	for name, src := range map[string]string{
		"a comment naming it":        "package b\n\n// a word, then " + strconv.Quote(marker) + "\nconst m = 1\n",
		"a help sentence naming it":  "package c\n\nconst help = " + strconv.Quote("one word per line, "+strconv.Quote(marker)+" after a word") + "\n",
		"a sample list holding it":   "package d\n\nconst list = " + strconv.Quote("zorblax\nquuxfrob"+marker+"\n") + "\n",
		"a string joined with other": "package e\n\nconst m = \"word \" + \"!docs\" + \" more\"\n",
	} {
		if got, err := rwDocsMarkerLiterals("y.go", []byte(src)); err != nil || len(got) != 0 {
			t.Errorf("control (%s): %q gave %q, %v; want nothing", name, src, got, err)
		}
	}
	if got, err := rwImports("z.go", []byte("package z\n\nimport (\n\t\"strings\"\n\twl \""+rwWordsPackage+"\"\n)\n")); err != nil || !slices.Equal(got, []string{"strings", rwWordsPackage}) {
		t.Errorf("control: rwImports gave %q, %v; want strings and %s", got, err, rwWordsPackage)
	}

	root := repoRoot(t)
	var holders []string
	files, toolImports := 0, false
	var repoTestImports []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || rel == "shared/words") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		files++
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		found, err := rwDocsMarkerLiterals(p, src)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			holders = append(holders, rel)
		}
		imports, err := rwImports(p, src)
		if err != nil {
			return err
		}
		switch {
		case rel == "repo_test.go":
			repoTestImports = imports
		case strings.HasPrefix(rel, "tools/mingos-release/") && !strings.HasSuffix(rel, "_test.go") && slices.Contains(imports, rwWordsPackage):
			toolImports = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 20 {
		t.Fatalf("walked %d Go files; expected the whole module", files)
	}
	if repoTestImports == nil {
		t.Fatalf("repo_test.go was not among the files walked")
	}
	if len(holders) > 0 {
		t.Errorf("the list's format is parsed outside shared/words: %v spell its marker %q", holders, marker)
	}
	if !slices.Contains(repoTestImports, rwWordsPackage) {
		t.Errorf("repo_test.go, the repository's scan, does not read the list through %s", rwWordsPackage)
	}
	if !toolImports {
		t.Errorf("no non-test Go file of tools/mingos-release imports %s: the release tool reads the list some other way", rwWordsPackage)
	}
}

// Intent:「顺手带上：仓库首页说明 README——mingos 是什么、Apache-2.0、有问题去 GitHub Issues」.
// Oracle: the three facts the sentence names, checked as literal anchors
// that any wording must carry (license id, the issues URL of the module path).
func TestReadmeStatesLicenseAndWhereToReportIssues(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "README.md"))
	if err != nil {
		t.Fatalf("README.md at the repository root: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "mingos") {
		t.Errorf("README.md does not mention mingos")
	}
	if !strings.Contains(s, "Apache-2.0") {
		t.Errorf("README.md does not state the license as Apache-2.0")
	}
	if !strings.Contains(s, "github.com/mingosx/mingos/issues") {
		t.Errorf("README.md does not point to github.com/mingosx/mingos/issues")
	}
}

// Intent:「仓根给 AI 看的说明文件写明项目外的文件归主会话动（文件名不叫 CLAUDE.md…）」.
// Oracle: a root AGENTS.md (the tool-neutral name; the tester's pick, see
// handback) that talks about the main session, and no root CLAUDE.md.
func TestRootAgentNotesExistAndAreNotNamedClaudeMd(t *testing.T) {
	root := repoRoot(t)
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.md")); err == nil {
		t.Errorf("CLAUDE.md exists at the repository root; the intent says the AI notes file must not be named that")
	}
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md at the repository root: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "主会话") && !strings.Contains(strings.ToLower(s), "main session") {
		t.Errorf("AGENTS.md does not say that files outside the project are the main session's to change")
	}
}

// Intent:「不做的：…Windows 与 Linux 上真跑（只编不跑）」and「Windows 那份文件按 Windows
// 编得过（`GOOS=windows go vet`）」. Oracle: the real toolchain as judge —
// go vet type-checks every package including tests for that GOOS; a
// non-zero exit is the failure, its output is shown.
//
//mingos:tier 2
func TestModuleCompilesForWindowsAndLinux(t *testing.T) {
	root := repoRoot(t)
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cache = t.TempDir()
	}
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			cmd := exec.Command(goTool(), "vet", "./...")
			cmd.Dir = root
			cmd.Env = []string{
				"PATH=" + filepath.Dir(goTool()) + ":/usr/bin:/bin",
				"GOCACHE=" + cache,
				// No home here (the test process is sealed): without a
				// GOMODCACHE, go takes every directory for the immutable
				// module cache and serves stale results from a reused
				// GOCACHE (code review r5) — give it one of its own.
				"GOMODCACHE=" + t.TempDir(),
				"GOTOOLCHAIN=local",
				"GOPROXY=off",
				"GOOS=" + goos,
				"GOARCH=amd64",
				"TMPDIR=" + os.TempDir(),
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("GOOS=%s go vet ./... failed: %v\n%s", goos, err, out)
			}
		})
	}
}

// Intent:「在 go.mod 里登记成工具、经 `go tool mingos-test` 起」and「这一张不引第三方」.
// Oracle: `go list -m all` (the module graph as the toolchain sees it) holds
// only this module, and go.mod carries the tool directive.
//
//mingos:tier 2
func TestGoModRegistersTheToolAndHasNoThirdPartyModules(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("go.mod: %v", err)
	}
	if !strings.Contains(string(data), "tool github.com/mingosx/mingos/tools/mingos-test/cmd/mingos-test") {
		t.Errorf("go.mod does not register github.com/mingosx/mingos/tools/mingos-test/cmd/mingos-test as a tool")
	}
	cmd := exec.Command(goTool(), "list", "-m", "all")
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + filepath.Dir(goTool()) + ":/usr/bin:/bin",
		"GOCACHE=" + t.TempDir(),
		"GOTOOLCHAIN=local",
		"GOPROXY=off",
		"TMPDIR=" + os.TempDir(),
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -m all: %v\n%s", err, out)
	}
	if mods := strings.Fields(strings.TrimSpace(string(out))); len(mods) != 1 || mods[0] != "github.com/mingosx/mingos" {
		t.Errorf("go list -m all = %q; want only github.com/mingosx/mingos", strings.TrimSpace(string(out)))
	}
}

// Intent 怎么做:「仓根补 `.gitignore` 挡 `.DS_Store`」. Oracle: git itself, in a fresh
// repository holding only a copy of the root .gitignore (so no global,
// system or .git/info/exclude rule of this clone helps — review r2 L7):
// `git check-ignore` says a .DS_Store at the root and deep in a
// subdirectory are ignored, and go.mod is not (the control: check-ignore
// really answers).
func TestGitignoreKeepsOutDSStore(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".gitignore"))
	if err != nil {
		t.Fatalf(".gitignore at the repository root: %v", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	gitEnv := []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + t.TempDir()}
	mk := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "init", "-q")
	mk.Env = gitEnv
	if out, err := mk.CombinedOutput(); err != nil {
		t.Fatalf("creating the scratch repository: %v\n%s", err, out)
	}
	check := func(path string) int {
		cmd := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "check-ignore", "-q", "--no-index", path)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + t.TempDir()}
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		if err != nil {
			t.Fatalf("git check-ignore %s: %v", path, err)
		}
		return 0
	}
	if code := check("go.mod"); code != 1 {
		t.Fatalf("control: git check-ignore go.mod exited %d; want 1 (not ignored)", code)
	}
	for _, p := range []string{".DS_Store", "docs/intents/.DS_Store", "root/cmd/mingos/.DS_Store"} {
		if code := check(p); code != 0 {
			t.Errorf("git check-ignore %s exited %d; want 0: the root .gitignore must keep .DS_Store out everywhere", p, code)
		}
	}
}

// Intent 他要什么「Go 的实测事实有了固定的家」; 怎么做「Go 栈记录住代码仓 `docs/` 下一份…每条标实测
// 版本（Go 1.27.4）」(测试标准「定位」: 记录里的事实标它实测的版本). Oracle: the file
// docs/go-stack.md holds facts as top-level list items, and every one of
// them names the Go version it was measured on.
func TestGoStackRecordMarksEveryFactWithTheGoVersion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "go-stack.md"))
	if err != nil {
		t.Fatalf("the Go stack record docs/go-stack.md: %v", err)
	}
	version := regexp.MustCompile(`Go 1\.\d+(\.\d+)?`)
	items := 0
	for i, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		items++
		if !version.MatchString(line) {
			t.Errorf("docs/go-stack.md line %d is a fact without the Go version it was measured on: %q", i+1, line)
		}
	}
	// 测试标准「定位」: a stack record writes at least whether tests run in
	// parallel, whether results are cached, whether there is a fake clock,
	// the standard pieces, the stack's traps and what the runner cannot do —
	// six things, one fact each at the least (review r3 L9).
	if items < 6 {
		t.Errorf("docs/go-stack.md holds %d fact(s) (top-level \"- \" list items); a stack record has at least six", items)
	}
}
