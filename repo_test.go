package mingos

// Repository-level checks: the public-repo discipline, the documents the
// intent asks for alongside the entry, and the "compile only" promise for
// Windows and Linux.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"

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
// for its controls.
const wordsFileVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// forbidden is one word of the list, and where it is checked.
type forbidden struct {
	word          string // lower case: the scan ignores case
	outsideOfDocs bool   // " !docs" after the word: not checked under the top-level docs/ (the old series may be named in history there)
	line          int    // its line in the list, for reports that never repeat the word
}

// parseWordList reads the list's format. The main session's dispatch of
// 2026-12-15 set it: one word per line, case ignored; a line starting with #
// is a comment; " !docs" after a word keeps it out of docs/; blank lines
// skipped. The tester set the edges (to be registered by the main session):
// spaces around a line do not count; a comment may be indented; the marker
// is exactly one space and lower case; a word holds no space of any kind
// (Unicode spaces and a byte order mark included); any other line makes the
// whole list unusable — a line misread as a word would silently never match.
func parseWordList(data []byte) ([]forbidden, error) {
	var out []forbidden
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := forbidden{line: i + 1}
		if w, ok := strings.CutSuffix(line, " !docs"); ok {
			line, f.outsideOfDocs = w, true
		}
		if line == "" || strings.ContainsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }) ||
			strings.Contains(strings.ToLower(line), "!docs") {
			return nil, fmt.Errorf("line %d of the word list is not one word, optionally followed by \" !docs\"", i+1)
		}
		f.word = strings.ToLower(line)
		out = append(out, f)
	}
	return out, nil
}

// loadWordList reads the list path names. why is empty when the words can be
// used; otherwise it says why the repository cannot be judged — given but
// not absolute, unreadable, not of the format, or holding no word ([裁]
// 06:16: such a run records the scan not processed).
func loadWordList(path string) (words []forbidden, why string) {
	if !filepath.IsAbs(path) {
		return nil, wordsFileVar + " is not an absolute path"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "the word list named by " + wordsFileVar + " cannot be read: " + err.Error()
	}
	words, err = parseWordList(data)
	if err != nil {
		return nil, err.Error()
	}
	if len(words) == 0 {
		return nil, "the word list named by " + wordsFileVar + " holds no word"
	}
	return words, ""
}

// scanTracked judges one tracked file: its path and its content, both
// public in the repository (review r2 L3). It returns the indexes (in
// words) of the words found.
func scanTracked(words []forbidden, path string, content []byte) []int {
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
func scanForForbidden(words []forbidden, path string, content []byte) []int {
	lower := bytes.ToLower(content)
	inDocs := strings.HasPrefix(filepath.ToSlash(path), "docs/")
	var hits []int
	for i, f := range words {
		if f.outsideOfDocs && inDocs {
			continue
		}
		if bytes.Contains(lower, []byte(f.word)) {
			hits = append(hits, i)
		}
	}
	return hits
}

// The list's format (the dispatch of 2026-12-15:「格式：一行一个词，不分大小写；# 开头是
// 注释；词后带 " !docs" 的不扫 docs/；空行忽略」) and the edges the tester set (see
// parseWordList; review r14 中2, r15 低1: every edge, each where the right
// reading and an easy wrong one differ). Oracle: lists written by
// hand with made-up words, and the entries — or the refusal — each gives.
func TestWordListFormat(t *testing.T) {
	good := "# a comment\r\n\n   \n  # an indented comment\nZorblax\n  quuxfrob !docs  \nwib#ble\n"
	want := []forbidden{{word: "zorblax", line: 5}, {word: "quuxfrob", outsideOfDocs: true, line: 6}, {word: "wib#ble", line: 7}}
	if got, err := parseWordList([]byte(good)); err != nil || !slices.Equal(got, want) {
		t.Errorf("parseWordList(good) = %+v, %v; want %+v", got, err, want)
	}
	if got, err := parseWordList([]byte("# only comments\n\n")); err != nil || len(got) != 0 {
		t.Errorf("a list of comments and blank lines gave %+v, %v; want no word and no error", got, err)
	}
	for name, bad := range map[string]string{
		"marker in upper case":           "zorblax !DOCS\n",
		"marker after a tab":             "zorblax\t!docs\n",
		"marker after two spaces":        "zorblax  !docs\n",
		"two words on a line":            "zorb lax\n",
		"the marker alone":               "!docs\n",
		"a good line, then a bad one":    "zorblax\nquux frob\n",
		"marker in upper case, no space": "zorblax!DOCS\n",
		"a byte order mark":              "\ufeffzorblax\n",
		"a no-break space inside":        "zorb\u00a0lax\n",
		"an ideographic space inside":    "zorb\u3000lax\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := parseWordList([]byte(bad)); err == nil {
				t.Errorf("parseWordList(%q) = %+v and no error; a line not of the format must make the list unusable", bad, got)
			}
		})
	}
}

// [裁] 06:16「给了却读不出，或读出零个词，记没处理完」(review r14 中1). Oracle: each
// way the given list can fail gives a reason (the real scan then skips —
// the entry's 'not processed'); a good list gives its words and no reason.
func TestWordListThatCannotBeUsedGivesAReason(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if words, why := loadWordList(write("good.txt", "zorblax\n")); why != "" || len(words) != 1 {
		t.Fatalf("control: a good list gave %+v, %q", words, why)
	}
	rows := []struct {
		name, path, says string // says: what the reason must name, to tell the rows apart (review r15 低2)
	}{
		{"not there", filepath.Join(dir, "missing.txt"), "cannot be read"},
		{"a directory", dir, "cannot be read"},
		{"relative path", "repo_test.go", "absolute"}, // exists relative to the package directory: only the rule refuses it
		{"no word", write("empty.txt", "# nothing here\n\n"), "no word"},
		{"not of the format", write("bad.txt", "zorb lax\n"), "line 1"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			words, why := loadWordList(r.path)
			if why == "" {
				t.Errorf("loadWordList(%s) = %+v and no reason; the repository cannot be judged with it", r.name, words)
			} else if !strings.Contains(why, r.says) {
				t.Errorf("loadWordList(%s) reason %q does not say %q", r.name, why, r.says)
			}
		})
	}
}

// reportName is how a report names tracked file number n (from 0) of git
// ls-files: by its path, unless the path holds any word of the list — then
// by its number only, in every report about that file (review r15 中2, r16
// 中1).
func reportName(words []forbidden, n int, path string) string {
	if len(scanForForbidden(words, path, []byte(path))) > 0 {
		return fmt.Sprintf("number %d of git ls-files (path withheld)", n+1)
	}
	return path
}

// Oracle for reportName (review r16 中1): with made-up words, a path holding
// one where it counts is never shown; a clean path is, and so is a docs/
// path holding only a !docs word (that is allowed there, as public as ever).
func TestAReportNeverShowsAPathHoldingAWord(t *testing.T) {
	words, err := parseWordList([]byte("zorblax\nquuxfrob !docs\n"))
	if err != nil {
		t.Fatal(err)
	}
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
	words, err := parseWordList([]byte("zorblax\nquuxfrob !docs\n"))
	if err != nil {
		t.Fatal(err)
	}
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
// lists it. Given but unusable (see loadWordList), the repository cannot be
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
	words, why := loadWordList(path)
	if why != "" {
		t.Skip(why)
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
			t.Errorf("tracked file %s holds, in its path or content, the word on line %d of the list", name, words[h].line)
		}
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
