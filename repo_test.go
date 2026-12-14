package mingos

// Repository-level checks: the public-repo discipline, the documents the
// intent asks for alongside the entry, and the "compile only" promise for
// Windows and Linux.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// forbiddenWords are assembled at run time so this file itself never
// contains them (intent: 具体字样只住测试代码里、运行时拼出来).
func forbiddenWords() []string {
	return []string{
		strings.Join([]string{"place", "holder1"}, ""),
		strings.Join([]string{"place", "holder2"}, ""),
	}
}

// scanForForbidden is the single judging function used both for the real
// tracked files and for the positive control below.
func scanForForbidden(content []byte) []string {
	lower := bytes.ToLower(content)
	var hits []string
	for _, w := range forbiddenWords() {
		if bytes.Contains(lower, []byte(w)) {
			hits = append(hits, w)
		}
	}
	return hits
}

// Intent:「代码、文档、报错、测试样本里不出现能指到他本人的字样」——「仓里任何受版本控制的
// 文件（意图页也算）都不含能指到他本人的字样与另一家工作室的名字」.
// Oracle: git's own list of tracked files (working-tree content), scanned
// case-insensitively. Positive control in the same test: the same judging
// function must flag a sample built at run time, otherwise a broken scanner
// would pass the real scan trivially.
//
//mingos:tier 2
func TestNoTrackedFileContainsForbiddenWords(t *testing.T) {
	sample := []byte("contact: " + strings.ToUpper(forbiddenWords()[0][:1]) + forbiddenWords()[0][1:] + "@example.invalid / " + forbiddenWords()[1])
	if hits := scanForForbidden(sample); len(hits) != len(forbiddenWords()) {
		t.Fatalf("positive control: scanner found %v in a sample holding every forbidden word", hits)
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
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Errorf("read tracked file %s: %v", f, err)
			continue
		}
		if hits := scanForForbidden(data); len(hits) > 0 {
			t.Errorf("tracked file %s contains forbidden word(s) %v", f, hits)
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
