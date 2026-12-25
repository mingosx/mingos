//go:build linux || (unix && releasetests)

package main

// Where these tests run. The release tool runs on GitHub's hosted Linux
// machines only (release.yml: guard, build, draft and publish-draft), so
// that is where the verdict runs its tests (intent 2026-12-26「安装链重做」怎么做
// 「发版工具的测试只在它真运行的 Linux 上进托管判决，Mac 上写测试的人带一个构建标签照样跑得了；这个包另
// 加并行」). On a Mac, with the build tag, from the repository root:
//
//	GOFLAGS=-tags=releasetests go tool mingos-test TestBuildIgnoresTheCallersGOFLAGS
//
// Without the tag they are listed there as excluded by the platform. Every
// test runs in parallel with the others: each has a world of its own, and
// what they share is made once (setup, seedFor, reference).
//
// Harness for the command-boundary tests of the release tool,
// mingos-release. It was built for intent 2026-12-16 (怎么做「发版工具住
// `tools/mingos-release`……两个子命令：`build <提交>` 与 `publish <提交>
// --dry-run|--yes`」); intent 2026-12-18「发 v0.1.0」 retired publish (①「本机
// `go tool mingos-release publish` 退役、代码删掉」) and added guard, draft and
// publish-draft, which run on GitHub's hosted machines with the run's own
// temporary token.
//
// Stand-ins, as the intent names them (替身「GitHub 一侧用 PATH 前置的假 `gh`（测试进程里
// 没有令牌、家目录封死，漏拦也碰不到真仓）；远端用本地裸仓；编译用真的 go 与真的 git；私有词表用测试
// 自己的假词表」):
//   - The repository. Every world holds a bare repository standing for
//     GitHub's git side (remote) and the main checkout cloned from it
//     (local, origin = remote), two commits on main: base and head. The
//     content is a copy of this module's non-test sources (no hidden
//     entries, no testdata — the working tree's .git may point at the real
//     repository), plus one test file of its own (fixture_test.go) so that
//     the real verdict has a test to run. git in the copies is pinned with
//     GIT_DIR and GIT_WORK_TREE. Commits are authored by quillfeather, a
//     word of the fake list, and head's message holds "@quillfeather": a
//     release note made from the author or the message is caught.
//   - The fixture's one test passes, or, in the variant "red", fails; the
//     retired publish ran the real verdict on it. No command of the tool
//     runs the verdict now: on the hosted path the merge queue has judged
//     the commit, and guard reads that judgement (ci.yml's gate check).
//   - GitHub's release side is fakegh (testdata/fakegh), first on PATH as
//     gh. It keeps its releases in a state file of the world and logs every
//     call. Its surface and shapes follow gh 2.106.1 (see its own header).
//     A world's tag lives in the bare repository: fakegh reads tags there and
//     creates the tag there when a draft is published, as GitHub does.
//   - git on PATH is a shim that logs the name of the process that started
//     it and its arguments (git-args.log) and its environment
//     (git-env.log), then runs the real git: neither token — the world's,
//     nor the run's — is ever an argument of gh or git or in git's
//     environment, and the tool's own git calls (started by mingos-release,
//     not by go) must go through the shim.
//   - The word list is the world's own file, in the format of the private
//     list (repo_test.go: one word per line, case ignored, # comments, a
//     " !docs" marker after a word): quillfeather, and zorbwick !docs.
//
// Worlds. Each test has a fake home of its own (HOME; no XDG variable
// unless a test sets XDG_CACHE_HOME), so the cache base is <home>/.cache
// and the fixed release directory <home>/.cache/mingos/release. The tool is
// started as the binary built once from this module (go build
// ./tools/mingos-release/cmd/mingos-release), working directory the main
// checkout, stdin /dev/null, stdout and stderr pipes: nobody is there.
// GH_TOKEN carries a made-up token; the token is never in an argument. The
// network is closed to the tool and everything it starts: every proxy
// variable points at a closed local port, GOPROXY is off, and GH_CONFIG_DIR
// lies in the fake home — a real gh reached by mistake has no login and no
// way out (it could still read the login keychain; the tool is trusted to
// start gh by name, through PATH, where the fake stands first).
//
// Contract read from the tool (the intent names the stages, the inputs and
// what each Go subcommand checks; the command lines, codes and fields are
// the tester's, asked for testability — each test says which it fixes):
//   - machine output: stdout exactly one JSON object, stderr silent.
//   - every output carries program "mingos-release" (--version adds version,
//     commit and modified; only program and a non-empty version are read).
//   - build <commit> [--out <dir>]: commit (full sha), tag (v plus the
//     version both programs carry), dir (absolute path of the release
//     directory: the fixed one, or --out's), files[{name, size, sha256}] —
//     every file it wrote, the programs, FORMAT and SHA256SUMS (intent
//     2026-12-18「`build` 加输出目录选项编进运行临时目录」「它编出的发布目录同样带
//     `FORMAT`」).
//   - guard, draft, publish-draft: see guard_test.go, draft_test.go and
//     publishdraft_test.go; they take the token only from GH_TOKEN, never
//     read /user, and name the repository to gh.
//   - errors: type "error", code, message, hint, details; exit 2 for usage,
//     a code from help's exit_codes in 3–125 for the others.
//   - gh is told the repository: -R mingosx/mingos or GH_REPO (the main
//     checkout's remote is not GitHub).
//   - --help: one JSON object with exit_codes[{code, name}] and
//     error_codes[{code, …}].

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	if shared.dir != "" {
		_ = os.RemoveAll(shared.dir)
	}
	os.Exit(code)
}

const (
	moduleImportPath = "github.com/mingosx/mingos"
	toolPkg          = "./tools/mingos-release/cmd/mingos-release"
	rootPkg          = "./root/cmd/mingos"
	installerPkg     = "./install/cmd/mingos-install"
	repoName         = "mingosx/mingos"
	author           = "quillfeather" // a word of the fake list
	headMessage      = "prepare the release, thanks @quillfeather"
	sumsName         = "SHA256SUMS"
	wordsVar         = "MINGOS_FORBIDDEN_WORDS_FILE"
	tokenVar         = "GH_TOKEN"
)

// bdFormatName and bdFormatContent are the release format's version file
// and the bytes the intent gives it (「`FORMAT` 只写一个数（最低读者版本，现为 1）」:
// the number and one newline), written out by hand.
const (
	bdFormatName    = "FORMAT"
	bdFormatContent = "1\n"
)

// The fake list (format of the private list, see the header).
const fakeWords = "# made-up words for the release tool's tests\nquillfeather\nzorbwick !docs\n"

// platforms are the four systems of a release, written out from the intent
// (「四个系统（darwin/arm64、linux/amd64、linux/arm64、windows/amd64）」).
var platforms = []struct{ goos, goarch string }{
	{"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"},
}

// wantNames is the file set of a release directory, written out by hand:
// the eight programs, FORMAT and SHA256SUMS, no darwin/amd64 (intent
// 2026-12-18 ⑥「发布格式…加格式版本号」:「发布格式文件 `FORMAT` 只写一个数（最低读者版本，现为
// 1），列进 `SHA256SUMS`」 — the requirement changed from nine files to ten).
var wantNames = []string{
	"FORMAT", "SHA256SUMS",
	"mingos-install_darwin_arm64", "mingos-install_linux_amd64", "mingos-install_linux_arm64", "mingos-install_windows_amd64.exe",
	"mingos_darwin_arm64", "mingos_linux_amd64", "mingos_linux_arm64", "mingos_windows_amd64.exe",
}

// programPackage maps a program file name to the main package it must be
// a build of, and its platform.
func programPackage(name string) (pkg, goos, goarch string) {
	base := strings.TrimSuffix(name, ".exe")
	prog, plat, _ := strings.Cut(base, "_")
	goos, goarch, _ = strings.Cut(plat, "_")
	switch prog {
	case "mingos":
		pkg = moduleImportPath + "/root/cmd/mingos"
	case "mingos-install":
		pkg = moduleImportPath + "/install/cmd/mingos-install"
	}
	return pkg, goos, goarch
}

func projectRoot(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(data), "module "+moduleImportPath+"\n") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod for %s above %s", moduleImportPath, filepath.Dir(file))
		}
		dir = parent
	}
}

func lookTool(name string, fallbacks ...string) string {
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

func goBin() string  { return lookTool("go", filepath.Join(runtime.GOROOT(), "bin", "go")) }
func gitBin() string { return lookTool("git", "/usr/bin/git") }

// shared holds what is built once per test binary.
var shared struct {
	once     sync.Once
	dir      string
	files    map[string][]byte // the module's non-test sources, by slash path
	tool     string            // the release tool binary
	fakegh   string            // the fake gh binary
	err      error
	mu       sync.Mutex
	seeds    map[string]*seedOnce
	refs     map[string]*refOnce
	toolHelp map[string]json.RawMessage
}

func setup(t testing.TB) {
	t.Helper()
	shared.once.Do(func() {
		shared.seeds = map[string]*seedOnce{}
		shared.refs = map[string]*refOnce{}
		if shared.dir, shared.err = os.MkdirTemp("", "mingos-release-e2e-"); shared.err != nil {
			return
		}
		root := projectRoot(t)
		if shared.files, shared.err = moduleSources(root); shared.err != nil {
			return
		}
		quietGo(t, filepath.Join(shared.dir, "toolhome"))
		shared.tool = filepath.Join(shared.dir, "bin", "mingos-release")
		cmd := exec.Command(goBin(), "build", "-buildvcs=false", "-o", shared.tool, toolPkg)
		cmd.Dir = root
		cmd.Env = goEnv(filepath.Join(shared.dir, "toolhome"))
		if out, err := cmd.CombinedOutput(); err != nil {
			shared.err = fmt.Errorf("building the release tool: %v\n%s", err, out)
			return
		}
		shared.fakegh, shared.err = buildFakeGH(root)
	})
	if shared.err != nil {
		t.Fatalf("harness setup: %v", shared.err)
	}
}

// quietGo turns Go telemetry off in a fake home (the mode file that `go
// telemetry off` writes, in the user configuration directory of macOS and
// of Linux). With it on, every go command started with that home leaves
// counter files behind and may start a detached child that writes there
// after the command has ended, racing the removal of the test's temporary
// directory (seen 2026-12-16 with go 1.27.4).
func quietGo(t testing.TB, home string) {
	t.Helper()
	for _, dir := range []string{filepath.Join(home, "Library", "Application Support"), filepath.Join(home, ".config")} {
		p := filepath.Join(dir, "go", "telemetry", "mode")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("off"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// buildFakeGH builds testdata/fakegh as a module of its own (standard
// library only) into the shared directory.
func buildFakeGH(root string) (string, error) {
	src, err := os.ReadFile(filepath.Join(root, "tools", "mingos-release", "cmd", "mingos-release", "testdata", "fakegh", "main.go"))
	if err != nil {
		return "", err
	}
	dir := filepath.Join(shared.dir, "fakegh-src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fakegh\n\ngo 1.27\n"), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), src, 0o644); err != nil {
		return "", err
	}
	bin := filepath.Join(shared.dir, "bin", "fakegh")
	cmd := exec.Command(goBin(), "build", "-buildvcs=false", "-o", bin, ".")
	cmd.Dir = dir
	cmd.Env = goEnv(filepath.Join(shared.dir, "toolhome"))
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building fakegh: %v\n%s", err, out)
	}
	return bin, nil
}

// moduleSources reads every regular file of the working tree but test
// files, hidden entries and testdata directories.
func moduleSources(root string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel != "." && (strings.HasPrefix(d.Name(), ".") || (d.IsDir() && d.Name() == "testdata")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || strings.HasSuffix(rel, "_test.go") || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	return files, err
}

// goEnv is the environment of the harness's own go and git children.
func goEnv(home string) []string {
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cache = filepath.Join(shared.dir, "gocache")
	}
	return []string{
		"PATH=" + filepath.Dir(goBin()) + ":" + filepath.Dir(gitBin()) + ":/usr/bin:/bin",
		"HOME=" + home,
		"GOCACHE=" + cache,
		"GOMODCACHE=" + filepath.Join(shared.dir, "modcache"),
		"GOTOOLCHAIN=local", "GOPROXY=off",
		"TMPDIR=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
}

func gitIn(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command(gitBin(), append([]string{"-c", "user.name=" + author, "-c", "user.email=" + author + "@example.invalid", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// pinned is env with git pinned to the work tree dir.
func pinned(env []string, dir string) []string {
	return append(slices.Clone(env), "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
}

// The fixture's own test: the real verdict runs it. It is of tier 3, which
// only a verdict (every tier) runs — a plain `go tool mingos-test` (tiers 1
// and 2) selects nothing here, so it cannot stand in for the verdict.
const fixtureTest = `package mingos_test

import (
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// TestFixture is the fixture's one test.
//
//mingos:tier 3
func TestFixture(t *testing.T) {%s}
`

// seed is a committed copy of the module: base, then head.
type seed struct {
	dir        string // work tree with its own .git
	base, head string // full shas
}

type seedOnce struct {
	once sync.Once
	s    seed
	err  error
}

// variants are the module copies the tests use, each made once.
//   - plain: the module as it is.
//   - red: the fixture's test, of tier 3, fails (the verdict does not pass).
//   - rtnext: both programs' version constants, whatever they read, read
//     rtNextVersion.
//   - tainted: each of the eight programs keeps, in a string of its own
//     (a file whose name picks that one system), one thing no product may
//     hold — a word of the list in mixed case (zORBwick, listed with
//     " !docs"), "/Users/…" or "/home/…" — so a scan leaving out any program
//     is caught (see taints).
var variants = map[string]struct {
	failing bool
	edit    func(files map[string][]byte) error
}{
	"plain": {},
	"red":   {failing: true},
	"rtnext": {edit: func(files map[string][]byte) error {
		return rtSetVersion(files, rtNextVersion, rtVersionFiles...)
	}},
	// bdbeta: both programs carry a version with a suffix (intent「不加 -beta
	// 后缀」).
	"bdbeta": {edit: func(files map[string][]byte) error {
		return rtSetVersion(files, rtNextVersion+"-beta", rtVersionFiles...)
	}},
	// bdsplit: only the installer reads rtNextVersion, the root what it
	// carries (intent「两个不一致 → 拒」).
	"bdsplit": {edit: func(files map[string][]byte) error {
		return rtSetVersion(files, rtNextVersion, rtVersionFiles[1])
	}},
	// bdbrokenwin: the root does not compile for Windows (a file only that
	// system builds holds a syntax error); every other program does — a
	// build that fails part way (intent ⑤「构建中途失败后不留临时目录」).
	"bdbrokenwin": {edit: func(files map[string][]byte) error {
		files["root/cmd/mingos/zz_broken_windows.go"] = []byte("package main\n\nfunc broken( {\n")
		return nil
	}},
	"tainted": {edit: func(files map[string][]byte) error {
		for prog, taint := range taints {
			pkg, goos, goarch := programPackage(prog)
			dir := strings.TrimPrefix(pkg, moduleImportPath+"/")
			files[dir+"/zz_kept_"+goos+"_"+goarch+".go"] = []byte("package main\n\nimport \"os\"\n\nfunc init() {\n\tif len(os.Args) > 999 {\n\t\tprintln(" + fmt.Sprintf("%q", taint) + ")\n\t}\n}\n")
		}
		return nil
	}},
}

// rtNextVersion is a version neither program carries.
const rtNextVersion = "0.98.7"

// rtVersionFiles hold the programs' version constants: the root's, the
// installer's.
var rtVersionFiles = []string{"root/cmd/mingos/main.go", "install/cmd/mingos-install/main.go"}

var rtVersionConst = regexp.MustCompile(`(?m)^const version = "([^"]*)"`)

// rtSetVersion makes the version constants in the given files read v; it is
// an error when one is not found, so a fixture that no longer finds them
// does not pass for a changed version.
func rtSetVersion(files map[string][]byte, v string, in ...string) error {
	for _, p := range in {
		if !rtVersionConst.Match(files[p]) {
			return fmt.Errorf("%s holds no line `const version = \"…\"`: the fixture no longer finds the version constant", p)
		}
		files[p] = rtVersionConst.ReplaceAll(files[p], []byte(`const version = "`+v+`"`))
	}
	return nil
}

// rtVersion is the version the module's root carries, read from its source.
func rtVersion(t *testing.T) string {
	t.Helper()
	setup(t)
	m := rtVersionConst.FindSubmatch(shared.files[rtVersionFiles[0]])
	if m == nil {
		t.Fatalf("%s holds no version constant", rtVersionFiles[0])
	}
	return string(m[1])
}

// taints is what each program of variant tainted keeps: every program one
// thing, each kind in programs of both families and of several systems.
var taints = map[string]string{
	"mingos_darwin_arm64":              "release made by " + "zORB" + "wick",
	"mingos_linux_amd64":               "/" + "Users/someone/src",
	"mingos_linux_arm64":               "/" + "home/someone/src",
	"mingos_windows_amd64.exe":         "built by " + "ZorbWick",
	"mingos-install_darwin_arm64":      "/" + "home/someone/src",
	"mingos-install_linux_amd64":       "made by " + "zorbWICK",
	"mingos-install_linux_arm64":       "/" + "Users/someone/src",
	"mingos-install_windows_amd64.exe": "/" + "home/someone/src",
}

// seedFor makes (once) the committed copy of a variant.
func seedFor(t testing.TB, name string) seed {
	t.Helper()
	setup(t)
	v, ok := variants[name]
	if !ok {
		t.Fatalf("no variant %q", name)
	}
	shared.mu.Lock()
	o, ok := shared.seeds[name]
	if !ok {
		o = &seedOnce{}
		shared.seeds[name] = o
	}
	shared.mu.Unlock()
	o.once.Do(func() { o.s, o.err = makeSeed(name, v.failing, v.edit) })
	if o.err != nil {
		t.Fatalf("seed %s: %v", name, o.err)
	}
	return o.s
}

func makeSeed(name string, failing bool, edit func(map[string][]byte) error) (seed, error) {
	dir := filepath.Join(shared.dir, "seed-"+name)
	files := map[string][]byte{}
	for k, v := range shared.files {
		files[k] = slices.Clone(v)
	}
	body := ""
	if failing {
		body = "\n\tt.Fatal(\"the fixture's verdict is meant to fail\")\n"
	}
	files["fixture_test.go"] = []byte(fmt.Sprintf(fixtureTest, body))
	if edit != nil {
		if err := edit(files); err != nil {
			return seed{}, err
		}
	}
	for rel, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return seed{}, err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return seed{}, err
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return seed{}, fmt.Errorf("the copy %s already holds a .git; refusing to run git there", dir)
	}
	env := pinned(goEnv(filepath.Join(shared.dir, "toolhome")), dir)
	s := seed{dir: dir}
	steps := [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "base"}}
	for _, args := range steps {
		if _, err := gitIn(dir, env, args...); err != nil {
			return seed{}, err
		}
	}
	var err error
	if s.base, err = gitIn(dir, env, "rev-parse", "HEAD"); err != nil {
		return seed{}, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		return seed{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "release-notes-draft.txt"), []byte("head of the fixture\n"), 0o644); err != nil {
		return seed{}, err
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", headMessage}} {
		if _, err := gitIn(dir, env, args...); err != nil {
			return seed{}, err
		}
	}
	if s.head, err = gitIn(dir, env, "rev-parse", "HEAD"); err != nil {
		return seed{}, err
	}
	return s, nil
}

// built is a program file the harness built itself, the way the intent
// says a release is built (「`CGO_ENABLED=0 -trimpath -buildvcs=true` 编齐四个系统的根与
// 安装程序」), from a clean clone of a seed at a commit: the expected bytes
// of a release (Go builds of one commit with -trimpath are byte-for-byte
// the same wherever the clone lies; checked 2026-12-16 with go 1.27.4).
type built struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type refOnce struct {
	once  sync.Once
	files []built // the eight programs, sorted by name
	dir   string  // where they lie
	err   error
}

// reference builds (once) the eight programs of commit c of a seed.
func reference(t testing.TB, name string, c string) []built {
	t.Helper()
	s := seedFor(t, name)
	if name != "plain" || c != s.head {
		warm(t)
	}
	key := name + "@" + c
	shared.mu.Lock()
	o, ok := shared.refs[key]
	if !ok {
		o = &refOnce{}
		shared.refs[key] = o
	}
	shared.mu.Unlock()
	o.once.Do(func() { o.files, o.dir, o.err = buildReference(s, key, c) })
	if o.err != nil {
		t.Fatalf("reference build of %s: %v", key, o.err)
	}
	return o.files
}

// warm has everything a release is compiled from in the build cache before
// any other release is built: the first caller builds one, the others wait.
// go does not share what is still being compiled, so releases started
// together on an empty cache each compile the standard library for all four
// systems — four tests at once took 246 s of processor time that way, 17 s
// on a full cache, and on a slow hosted machine ran one past its limit.
func warm(t testing.TB) {
	t.Helper()
	reference(t, "plain", seedFor(t, "plain").head)
}

// referenceFiles is the release directory of the reference build of c:
// the eight programs, FORMAT and SHA256SUMS over the nine, by name.
func referenceFiles(t testing.TB, name, c string) map[string][]byte {
	t.Helper()
	ref := reference(t, name, c)
	shared.mu.Lock()
	dir := shared.refs[name+"@"+c].dir
	shared.mu.Unlock()
	out := map[string][]byte{sumsName: []byte(wantSums(bdWithFormat(ref))), bdFormatName: []byte(bdFormatContent)}
	for _, f := range ref {
		data, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = data
	}
	return out
}

func buildReference(s seed, key, c string) ([]built, string, error) {
	dir := filepath.Join(shared.dir, "ref-"+strings.ReplaceAll(key, "@", "-"))
	env := goEnv(filepath.Join(shared.dir, "toolhome"))
	if _, err := gitIn(shared.dir, env, "clone", "-q", "--no-hardlinks", s.dir, dir); err != nil {
		return nil, "", err
	}
	if _, err := gitIn(dir, pinned(env, dir), "checkout", "-q", c); err != nil {
		return nil, "", err
	}
	out := filepath.Join(dir + "-out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, "", err
	}
	var files []built
	for _, p := range platforms {
		for _, prog := range []struct{ name, pkg string }{{"mingos", rootPkg}, {"mingos-install", installerPkg}} {
			name := prog.name + "_" + p.goos + "_" + p.goarch
			if p.goos == "windows" {
				name += ".exe"
			}
			target := filepath.Join(out, name)
			cmd := exec.Command(goBin(), "build", "-trimpath", "-buildvcs=true", "-o", target, prog.pkg)
			cmd.Dir = dir
			cmd.Env = append(pinned(env, dir), "CGO_ENABLED=0", "GOOS="+p.goos, "GOARCH="+p.goarch)
			if o, err := cmd.CombinedOutput(); err != nil {
				return nil, "", fmt.Errorf("go build %s for %s/%s: %v\n%s", prog.pkg, p.goos, p.goarch, err, o)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return nil, "", err
			}
			files = append(files, built{Name: name, Size: int64(len(data)), SHA256: sha(data)})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, out, nil
}

// checkSums holds a SHA256SUMS to the intent (「`SHA256SUMS` 要用裸文件名在发布目录里
// 生成」) in the format the installer and shasum -c read: exactly one line
// per program and one for FORMAT (intent 2026-12-18 ⑥「`FORMAT`…列进
// `SHA256SUMS`」, its fingerprint that of bdFormatContent), "<hex>  <name>"
// or "<hex> *<name>", the name bare, the fingerprint the file's; the order
// of the lines is free.
func checkSums(t *testing.T, data []byte, programs []built) {
	t.Helper()
	want := map[string]string{}
	for _, p := range bdWithFormat(programs) {
		want[p.Name] = p.SHA256
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		sum, rest, ok := strings.Cut(line, " ")
		if !ok || len(sum) != 64 || len(rest) < 2 || (rest[0] != ' ' && rest[0] != '*') {
			t.Errorf("SHA256SUMS line %q is not \"<sha256>  <name>\"", line)
			continue
		}
		name := rest[1:]
		if strings.ContainsAny(name, "/\\") {
			t.Errorf("SHA256SUMS names %q, not a bare file name", name)
		}
		if _, twice := got[name]; twice {
			t.Errorf("SHA256SUMS names %s twice", name)
		}
		got[name] = strings.ToLower(sum)
	}
	if mustJSON(got) != mustJSON(want) {
		t.Errorf("SHA256SUMS holds %v; want one line for each of the eight programs and FORMAT, %v", got, want)
	}
}

// bdWithFormat is files with FORMAT's entry added (or kept, when there),
// sorted by name: what SHA256SUMS lists beside the programs.
func bdWithFormat(files []built) []built {
	out := slices.DeleteFunc(slices.Clone(files), func(f built) bool { return f.Name == bdFormatName })
	out = append(out, built{Name: bdFormatName, Size: int64(len(bdFormatContent)), SHA256: sha([]byte(bdFormatContent))})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// wantSums is SHA256SUMS for the bare names, sorted by name: "<hex>
// <name>\n" per program (the harness's own, for the reference release).
func wantSums(files []built) string {
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "%s  %s\n", f.SHA256, f.Name)
	}
	return b.String()
}

func sha(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// world is one test's machine: a fake home, the bare remote, the main
// checkout, the fake GitHub, the shims and the word list.
type world struct {
	t      *testing.T
	seed   seed
	root   string
	home   string
	remote string // bare repository: GitHub's git side
	local  string // the main checkout, origin = remote
	bin    string // first on PATH: gh and git
	ghDir  string // fakegh's state and call log
	gitLog string
	gitEnv string // the git shim's log of each call's environment
	// stepFiles are the files a hosted runner hands a step to write into
	// (GITHUB_STEP_SUMMARY, GITHUB_OUTPUT; runnerEnv sets them): the job
	// summary is shown on the public run page like the log (review r5 低3).
	stepFiles []string
	words     string
	token     string
	tmp       string
	// otherToken is a valid token of another account (see initGitHub).
	otherToken string
	// runs is where each run of the tool began in gh's call log.
	runs []int
	// cwd, when set, is the working directory of the next run of the
	// tool instead of the main checkout when that run is one of
	// r4ShallowCommands, and is cleared by the next run whatever it is:
	// runnerEnv sets it to a checkout shaped like a hosted runner's (one
	// commit of history, r4RunnerCheckout; review r3 中2).
	cwd string
}

func newWorld(t *testing.T, variant string) *world {
	t.Helper()
	s := seedFor(t, variant)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var tok [12]byte
	_, _ = rand.Read(tok[:])
	w := &world{t: t, seed: s, root: root,
		home:       filepath.Join(root, "home"),
		remote:     filepath.Join(root, "remote.git"),
		local:      filepath.Join(root, "checkout"),
		bin:        filepath.Join(root, "bin"),
		ghDir:      filepath.Join(root, "github"),
		gitLog:     filepath.Join(root, "git-args.log"),
		gitEnv:     filepath.Join(root, "git-env.log"),
		words:      filepath.Join(root, "words.txt"),
		token:      "ghp_madeup" + hex.EncodeToString(tok[:]),
		otherToken: "ghp_otheraccount" + hex.EncodeToString(tok[:]),
		tmp:        filepath.Join(root, "tmp"),
	}
	for _, d := range []string{w.home, w.bin, w.ghDir, w.tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := goEnv(filepath.Join(root, "gitonly-home"))
	if _, err := gitIn(root, env, "clone", "-q", "--bare", s.dir, w.remote); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(root, env, "clone", "-q", w.remote, w.local); err != nil {
		t.Fatal(err)
	}
	w.write(w.words, fakeWords)
	quietGo(t, w.home)
	w.write(filepath.Join(w.bin, "gh"), "#!/bin/sh\nFAKEGH_STATE='"+w.ghDir+"' FAKEGH_REMOTE='"+w.remote+"' FAKEGH_GIT='"+gitBin()+"' exec '"+shared.fakegh+"' \"$@\"\n")
	w.write(filepath.Join(w.bin, "git"), "#!/bin/sh\nprintf '%s\\t%s\\n' \"$(ps -o comm= -p $PPID)\" \"$*\" >> '"+w.gitLog+"'\n/usr/bin/env >> '"+w.gitEnv+"'\nexec '"+gitBin()+"' \"$@\"\n")
	for _, p := range []string{filepath.Join(w.bin, "gh"), filepath.Join(w.bin, "git")} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.initGitHub()
	return w
}

func (w *world) write(p, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// releaseDir is the fixed release directory of this world.
func (w *world) releaseDir() string { return filepath.Join(w.home, ".cache", "mingos", "release") }

// env is the tool's environment: a fake home, the shims first on PATH, the
// word list and the token; an extra "NAME=value" replaces or adds, a bare
// "NAME" removes.
func (w *world) env(extra ...string) []string {
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cache = filepath.Join(shared.dir, "gocache")
	}
	env := []string{
		"HOME=" + w.home,
		"PATH=" + w.bin + ":" + filepath.Dir(goBin()) + ":" + filepath.Dir(gitBin()) + ":/usr/bin:/bin",
		"TMPDIR=" + os.TempDir(),
		"GOCACHE=" + cache,
		"GOMODCACHE=" + filepath.Join(shared.dir, "modcache"),
		"GOTOOLCHAIN=local", "GOPROXY=off",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		wordsVar + "=" + w.words,
		tokenVar + "=" + w.token,
		"GH_CONFIG_DIR=" + filepath.Join(w.home, ".config", "gh"),
	}
	// The files a hosted runner hands every step to write into: the job
	// summary is shown on the public run page like the log, so every run
	// of the tool gets them — build on the hosted machine as much as the
	// commands that talk to GitHub — and every run's privacy checks read
	// them (noTokenIn, noRunTokenIn; review r5 低3, r6 中1: the second
	// report of this place, so here and not in one caller).
	if w.stepFiles == nil {
		for _, v := range []string{"GITHUB_STEP_SUMMARY", "GITHUB_OUTPUT"} {
			f, err := os.CreateTemp(w.root, strings.ToLower(v)+"-*")
			if err != nil {
				w.t.Fatal(err)
			}
			f.Close()
			w.stepFiles = append(w.stepFiles, f.Name())
		}
	}
	env = append(env, "GITHUB_STEP_SUMMARY="+w.stepFiles[0], "GITHUB_OUTPUT="+w.stepFiles[1])
	for _, k := range proxyVars {
		env = append(env, k+"="+closedProxy)
	}
	for _, e := range extra {
		k, _, _ := strings.Cut(e, "=")
		env = slices.DeleteFunc(env, func(x string) bool { return strings.HasPrefix(x, k+"=") })
		if strings.Contains(e, "=") {
			env = append(env, e)
		}
	}
	return env
}

type result struct {
	code           int
	stdout, stderr []byte
}

type runOpts struct {
	stdin  *os.File // nil: /dev/null
	stdout *os.File // nil: a pipe the harness reads
	dir    string   // "": the main checkout
	bin    string   // "": the release tool
}

// closedProxy is a local port nothing listens on: every proxy variable
// points there, so a request that would leave the machine fails at once.
const closedProxy = "http://127.0.0.1:9"

var proxyVars = []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "all_proxy"}

// limit bounds one run of the tool: a publish builds eight programs twice
// and runs a verdict.
const limit = 4 * time.Minute

func (w *world) runWith(o runOpts, env []string, args ...string) result {
	w.t.Helper()
	bin := o.bin
	if bin == "" {
		bin = shared.tool
	}
	if bin == shared.tool && len(args) > 0 && args[0] == "build" {
		warm(w.t) // before the clock below starts
	}
	if bin == shared.tool && exists(w.ghStatePath()) {
		w.runs = append(w.runs, len(w.calls()))
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = w.local
	if w.cwd != "" && len(args) > 0 && slices.Contains(r4ShallowCommands, args[0]) {
		cmd.Dir = w.cwd
	}
	w.cwd = ""
	if o.dir != "" {
		cmd.Dir = o.dir
	}
	cmd.Env = env
	for _, e := range env {
		if strings.HasPrefix(e, "HOME=") && !strings.HasPrefix(e, "HOME="+w.root) {
			w.t.Fatalf("refusing to run with %s outside the world", e)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if o.stdin != nil {
		cmd.Stdin = o.stdin
	}
	var stdout, stderr bytes.Buffer
	if o.stdout != nil {
		cmd.Stdout = o.stdout
	} else {
		cmd.Stdout = &stdout
	}
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		w.t.Fatalf("starting %s: %v", bin, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(limit):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		w.t.Fatalf("%s %q did not end within %v\nstderr: %s", filepath.Base(bin), args, limit, stderr.Bytes())
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		w.t.Fatalf("running %s: %v", bin, err)
	}
	r := result{code: code, stdout: stdout.Bytes(), stderr: stderr.Bytes()}
	w.noTokenIn(r)
	return r
}

func (w *world) run(env []string, args ...string) result { return w.runWith(runOpts{}, env, args...) }

// noTokenIn: neither token the world gives the tool (its own and another
// account's) shows in what the tool prints, as it is or base64-encoded, nor
// in the arguments or the environment of any git the tool started (开发标准
// 「1.10」: errors, hints and logs never echo a credential; review r2 低3:
// the same test as for the run's token, r3SecretSeen). Nor does any word
// of the fake list (review r2 低4; intent 测什么「日志里不出现那个词」): every
// commit of the fixtures is authored by quillfeather and head's message
// holds "@quillfeather", so a tool that repeats a commit's author or
// message — guard, draft, publish-draft, build, refused or not — is caught
// on every run.
func (w *world) noTokenIn(r result) {
	w.t.Helper()
	// Every token the world hands out — its own, the other account's, and
	// the run's temporary token the hosted runner gives (review r7 低1) —
	// on every run, wherever it could surface.
	for _, tok := range []string{w.token, w.otherToken, w.runToken()} {
		for _, where := range r3SecretSeen(w, r, tok) {
			w.t.Errorf("a token the world gave the tool was %s", where)
		}
	}
	// What no public output may repeat — a word of the fake list, a path a
	// product holds (the tainted programs' "…someone/src"; review r7 中1,
	// the third report of this place: one check, every output, every run).
	for what, out := range map[string][]byte{"stdout": r.stdout, "stderr": r.stderr} {
		for _, word := range r3WordsIn(out) {
			w.t.Errorf("the tool's %s holds a word of the fake list (%s…)", what, word[:2])
		}
		if r7HoldsProductPath(out) {
			w.t.Errorf("the tool's %s repeats a path a product holds", what)
		}
	}
	for _, f := range r3StepFileWords(w) {
		w.t.Errorf("a step file the tool can write into holds a word of the fake list (%s)", f)
	}
	for _, f := range w.stepFiles {
		data, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) {
			w.t.Fatal(err)
		}
		if r7HoldsProductPath(data) {
			w.t.Errorf("the step file %s repeats a path a product holds", filepath.Base(f))
		}
	}
}

// r7HoldsProductPath: out repeats the part of a path one of the tainted
// programs holds that points to a person — the home directory with its
// owner's name, "/home/someone", "/Users/someone" — in any case, whether
// the rest of the path follows or not (review r8 中1, the fourth report of
// this place: judged by what points to him, not by one whole spelling).
func r7HoldsProductPath(out []byte) bool {
	low := strings.ToLower(string(out))
	for _, taint := range taints {
		if !strings.HasPrefix(taint, "/") {
			continue
		}
		parts := strings.SplitN(strings.TrimPrefix(taint, "/"), "/", 3)
		if len(parts) < 2 {
			continue
		}
		if strings.Contains(low, strings.ToLower("/"+parts[0]+"/"+parts[1])) {
			return true
		}
	}
	return false
}

// r3WordsIn are the words of the fake list out holds, case ignored.
func r3WordsIn(out []byte) []string {
	var found []string
	low := strings.ToLower(string(out))
	for _, word := range r3Words() {
		if strings.Contains(low, word) {
			found = append(found, word)
		}
	}
	return found
}

// The checks every run of the tool goes through (noTokenIn) find what
// they are for (review r2 低3、低4; 测试标准「门与防线的验法」: a check that
// never fires and one that is green look the same). Oracle: made-up
// output and git logs, each holding one thing the checks must see — a
// word of the fake list in another case, the token as it is, base64 in an
// Authorization header, the token in git's environment — and a clean one
// they must not flag.
func TestHarnessPrivacyChecksSeeATokenOrAListWordWhereverItShows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w := &world{t: t, gitLog: filepath.Join(dir, "git-args.log"), gitEnv: filepath.Join(dir, "git-env.log")}
	tok := "ghs_r3madeuptokenvalue0123456789"
	if got := r3WordsIn([]byte(`{"notes":"thanks @QuillFeather"}`)); len(got) != 1 {
		t.Errorf("r3WordsIn found %q in output naming a word of the list in another case; want it", got)
	}
	if got := r3WordsIn([]byte(`{"ok":true}`)); len(got) != 0 {
		t.Errorf("r3WordsIn found %q in clean output", got)
	}
	if got := r3SecretSeen(w, result{stdout: []byte(`{"t":"` + tok + `"}`)}, tok); len(got) != 1 {
		t.Errorf("the token on stdout: seen %q; want stdout", got)
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
	if got := r3SecretSeen(w, result{stderr: []byte("Authorization: Basic " + basic)}, tok); len(got) != 1 {
		t.Errorf("the token base64-encoded on stderr: seen %q; want stderr", got)
	}
	if err := os.WriteFile(w.gitEnv, []byte("PATH=/usr/bin\nGIT_ASKPASS_TOKEN="+tok+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r3SecretSeen(w, result{}, tok); len(got) != 1 {
		t.Errorf("the token in git's environment: seen %q; want the environment", got)
	}
	if err := os.WriteFile(w.gitEnv, []byte("PATH=/usr/bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r3SecretSeen(w, result{stdout: []byte("{}")}, tok); len(got) != 0 {
		t.Errorf("clean output and logs: seen %q; want nothing", got)
	}
	// The job summary a step writes is public too (review r5 低3).
	summary := filepath.Join(dir, "github_step_summary-x")
	if err := os.WriteFile(summary, []byte("## draft\n"+tok+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.stepFiles = []string{summary}
	if got := r3SecretSeen(w, result{}, tok); len(got) != 1 {
		t.Errorf("the token in the job summary: seen %q; want the step file", got)
	}
	if !r7HoldsProductPath([]byte(`{"findings":[{"file":"x","paths":["/home/SOMEONE/src"]}]}`)) || !r7HoldsProductPath([]byte(`{"home":"/Users/someone"}`)) || r7HoldsProductPath([]byte(`{"dir":"/home/runner/work"}`)) {
		t.Errorf("r7HoldsProductPath does not tell a product's path from a runner's own")
	}
	// A word of the list in a step file is seen too (review r6 低1); a
	// clean one is not.
	cw := &world{t: t, stepFiles: []string{summary}}
	if err := os.WriteFile(summary, []byte("## draft\nthanks @QuillFeather\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r3StepFileWords(cw); len(got) != 1 {
		t.Errorf("a list word in the job summary: seen %q; want it", got)
	}
	if err := os.WriteFile(summary, []byte("## draft\nall clean\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r3StepFileWords(cw); len(got) != 0 {
		t.Errorf("a clean job summary: seen %q; want nothing", got)
	}
}

// r3StepFileWords are the step files of w that hold a word of the fake
// list, as "<file>: <word's first two letters>…".
func r3StepFileWords(w *world) []string {
	var found []string
	for _, f := range w.stepFiles {
		data, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) {
			w.t.Fatal(err)
		}
		for _, word := range r3WordsIn(data) {
			found = append(found, filepath.Base(f)+": "+word[:2]+"…")
		}
	}
	return found
}

// r3SecretSeen is where tok shows — as it is or inside a base64 run
// (r2HoldsSecret) — in the tool's stdout or stderr, or in an argument or
// the environment of a git the tool started (the git shim's logs).
func r3SecretSeen(w *world, r result, tok string) []string {
	w.t.Helper()
	var where []string
	if r2HoldsSecret(string(r.stdout), tok) {
		where = append(where, "printed on stdout")
	}
	if r2HoldsSecret(string(r.stderr), tok) {
		where = append(where, "printed on stderr")
	}
	// gh's arguments too, every run (review r8 低1): the fake logs each call.
	if w.ghDir != "" {
		for _, c := range w.calls() {
			for _, a := range c.Args {
				if r2HoldsSecret(a, tok) {
					where = append(where, fmt.Sprintf("an argument of gh %q", c.Args[:min(len(c.Args), 3)]))
					break
				}
			}
		}
	}
	logs := []struct{ path, what string }{{w.gitLog, "an argument of git"}, {w.gitEnv, "in the environment of git"}}
	for _, f := range w.stepFiles {
		logs = append(logs, struct{ path, what string }{f, "in the step file " + filepath.Base(f)})
	}
	for _, log := range logs {
		data, err := os.ReadFile(log.path)
		if err != nil && !os.IsNotExist(err) {
			w.t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if r2HoldsSecret(line, tok) {
				where = append(where, log.what)
				break
			}
		}
	}
	return where
}

// r3Words are the words of fakeWords, the one fake list: the first field
// of each line that is neither blank nor a comment (the marker after a
// word is a second field). Read here without the list's parser, which is
// under test elsewhere.
func r3Words() []string {
	var out []string
	for _, line := range strings.Split(fakeWords, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		out = append(out, strings.ToLower(f[0]))
	}
	if len(out) == 0 {
		panic("r3Words: fakeWords holds no word")
	}
	return out
}

// one is the single JSON object on stdout; stderr must be silent.
func (r result) one(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(r.stdout))
	var obj map[string]json.RawMessage
	if err := dec.Decode(&obj); err != nil || obj == nil {
		t.Fatalf("stdout is not one JSON object (exit %d): %v\nstdout: %s\nstderr: %s", r.code, err, r.stdout, r.stderr)
	}
	if dec.More() {
		t.Fatalf("stdout holds more than one JSON value: %s", r.stdout)
	}
	if len(bytes.TrimSpace(r.stderr)) != 0 {
		t.Errorf("stderr is not silent: %s", r.stderr)
	}
	return obj
}

func field[T any](t *testing.T, obj map[string]json.RawMessage, key string) T {
	t.Helper()
	var v T
	raw, ok := obj[key]
	if !ok {
		t.Fatalf("output has no %q: %s", key, mustJSON(obj))
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("output's %q is not %T: %v (%s)", key, v, err, raw)
	}
	return v
}

func str(t *testing.T, obj map[string]json.RawMessage, key string) string {
	t.Helper()
	return field[string](t, obj, key)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ok is the success object of a run that must exit 0.
func (r result) ok(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d; want 0\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	obj := r.one(t)
	if typ, has := obj["type"]; has && string(typ) == `"error"` {
		t.Fatalf("exit 0 with an error object: %s", r.stdout)
	}
	if str(t, obj, "program") != "mingos-release" {
		t.Errorf("program is %s; want mingos-release", obj["program"])
	}
	return obj
}

// errorObject checks a refusal: the error object with code, exit 2 for
// usage and a failure code of help's table (3–125) for the others.
func (r result) errorObject(t *testing.T, code string) map[string]json.RawMessage {
	t.Helper()
	obj := r.one(t)
	if str(t, obj, "type") != "error" || str(t, obj, "code") != code {
		t.Fatalf("exit %d with %s; want an error object with code %s", r.code, r.stdout, code)
	}
	if p, ok := obj["program"]; !ok || string(p) != `"mingos-release"` {
		t.Errorf("the error object's program is %s; want mingos-release", p)
	}
	if code == "usage" {
		if r.code != 2 {
			t.Errorf("usage error exited %d; want 2", r.code)
		}
		return obj
	}
	r.exitsRegisteredFailure(t)
	return obj
}

// exitsRegisteredFailure: the exit code is in 3–125 and in help's table.
func (r result) exitsRegisteredFailure(t *testing.T) {
	t.Helper()
	if r.code < 3 || r.code > 125 {
		t.Errorf("exit %d; want a failure code in 3–125", r.code)
		return
	}
	codes, ok := helpExits()
	if !ok {
		return // help itself is judged by its own test; one broken help must not redden every refusal
	}
	if !slices.Contains(codes, r.code) {
		t.Errorf("exit %d is not in help's exit_codes %v", r.code, codes)
	}
}

// helpExits reads the exit codes of the tool's --help, without failing
// the test that asks.
func helpExits() ([]int, bool) {
	cmd := exec.Command(shared.tool, "--help")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	var doc struct {
		Exits []struct {
			Code int `json:"code"`
		} `json:"exit_codes"`
	}
	if json.Unmarshal(out, &doc) != nil || len(doc.Exits) == 0 {
		return nil, false
	}
	var codes []int
	for _, e := range doc.Exits {
		codes = append(codes, e.Code)
	}
	return codes, true
}

// toolHelp is the tool's --help document, read once.
func toolHelp(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	shared.mu.Lock()
	doc := shared.toolHelp
	shared.mu.Unlock()
	if doc != nil {
		return doc
	}
	w := newWorld(t, "plain")
	doc = w.run(w.env(), "--help").ok(t)
	shared.mu.Lock()
	shared.toolHelp = doc
	shared.mu.Unlock()
	return doc
}

// listed is a files[] entry of the tool's output.
type listed = built

func files(t *testing.T, obj map[string]json.RawMessage) []listed {
	t.Helper()
	fs := field[[]listed](t, obj, "files")
	sort.Slice(fs, func(i, j int) bool { return fs[i].Name < fs[j].Name })
	return fs
}

// dirFiles reads every entry of a release directory: name → bytes.
func dirFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading the release directory: %v", err)
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			t.Errorf("the release directory holds %s, which is not a regular file", e.Name())
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = data
	}
	return out
}

func names[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// checkProgram reads a program's build information, without running it,
// and checks it against the intent (「核每个程序的构建信息（主包、平台、提交号、未改动）」,
// 「`CGO_ENABLED=0 -trimpath -buildvcs=true`」).
func checkProgram(t *testing.T, name string, data []byte, commit string) {
	t.Helper()
	pkg, goos, goarch := programPackage(name)
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		t.Errorf("%s carries no build information: %v", name, err)
		return
	}
	set := map[string]string{}
	for _, s := range info.Settings {
		set[s.Key] = s.Value
	}
	for k, want := range map[string]string{
		"GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "0", "-trimpath": "true",
		"vcs": "git", "vcs.revision": commit, "vcs.modified": "false",
	} {
		if set[k] != want {
			t.Errorf("%s: build setting %s is %q; want %q", name, k, set[k], want)
		}
	}
	if info.Path != pkg {
		t.Errorf("%s is a build of %s; want %s", name, info.Path, pkg)
	}
}

// tree is a work tree's state: every file below dir but .git (relative
// path → mode and sha256), plus git's own view of HEAD and status.
func (w *world) tree(dir string) map[string]string {
	w.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		v := info.Mode().String()
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			v += " " + sha(data)
		}
		out[rel] = v
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	env := pinned(goEnv(filepath.Join(w.root, "gitonly-home")), dir)
	for _, q := range [][]string{{"rev-parse", "HEAD"}, {"symbolic-ref", "HEAD"}, {"status", "--porcelain=v1", "--untracked-files=all"}, {"stash", "list"}} {
		v, err := gitIn(dir, env, q...)
		if err != nil {
			w.t.Fatal(err)
		}
		out["git "+strings.Join(q, " ")] = v
	}
	return out
}

func sameMap(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for k, v := range before {
		if a, ok := after[k]; !ok {
			t.Errorf("%s: %s is gone", what, k)
		} else if a != v {
			t.Errorf("%s: %s changed: %q → %q", what, k, v, a)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("%s: %s appeared", what, k)
		}
	}
}

// remoteRefs is every ref of the bare remote with what it names.
func (w *world) remoteRefs() map[string]string {
	w.t.Helper()
	out, err := gitIn(w.root, append(goEnv(filepath.Join(w.root, "gitonly-home")), "GIT_DIR="+w.remote), "for-each-ref", "--format=%(refname) %(objectname)")
	if err != nil {
		w.t.Fatal(err)
	}
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if name, obj, ok := strings.Cut(line, " "); ok {
			refs[name] = obj
		}
	}
	return refs
}

// commitIn makes a commit in a clone (dir) of the remote: a new file of
// the given name; it returns the new full sha.
func (w *world) commitIn(dir, file, message string) string {
	w.t.Helper()
	env := pinned(goEnv(filepath.Join(w.root, "gitonly-home")), dir)
	w.write(filepath.Join(dir, "docs", file), message+"\n")
	for _, args := range [][]string{{"add", "--", filepath.Join("docs", file)}, {"commit", "-q", "-m", message}} {
		if _, err := gitIn(dir, env, args...); err != nil {
			w.t.Fatal(err)
		}
	}
	c, err := gitIn(dir, env, "rev-parse", "HEAD")
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// pushFromElsewhere moves the remote's main one commit ahead, from another
// clone: the main checkout knows nothing of it (no fetch).
func (w *world) pushFromElsewhere(file string) string {
	w.t.Helper()
	other := r10FreshDir(w, "elsewhere-"+file)
	env := goEnv(filepath.Join(w.root, "gitonly-home"))
	if _, err := gitIn(w.root, env, "clone", "-q", w.remote, other); err != nil {
		w.t.Fatal(err)
	}
	c := w.commitIn(other, file, "pushed from elsewhere "+file)
	if _, err := gitIn(other, pinned(env, other), "push", "-q", "origin", "main"); err != nil {
		w.t.Fatal(err)
	}
	return c
}

// sumsCheck runs the real shasum (or sha256sum) -c over SHA256SUMS in dir:
// the convention GitHub releases follow (怎么做「写 `SHA256SUMS`」).
func sumsCheck(t *testing.T, dir string) {
	t.Helper()
	var cmd *exec.Cmd
	if p, err := exec.LookPath("shasum"); err == nil {
		cmd = exec.Command(p, "-a", "256", "-c", sumsName)
	} else if p, err := exec.LookPath("sha256sum"); err == nil {
		cmd = exec.Command(p, "-c", sumsName)
	} else {
		t.Fatalf("neither shasum nor sha256sum is on PATH")
	}
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%s -c %s in the release directory: %v\n%s", filepath.Base(cmd.Path), sumsName, err, out)
	}
}

// homePaths are the strings no product may hold (intent 测什么「编出的程序里不含构建
// 机的家目录路径、`/Users/`、`/home/`」): the fake home, the world, the main
// checkout, and the two prefixes.
func (w *world) homePaths() []string {
	return []string{w.home, w.root, w.local, "/" + "Users/", "/" + "home/"}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// r10FreshDir is a new, empty directory below w.root named after prefix,
// for a clone: tests that share one world across subtests (actFresh) call
// the same helper more than once, and a fixed name would make the second
// clone fail on the first one's directory (the developer's report,
// 2026-12-18) — a red no implementation could turn green.
func r10FreshDir(w *world, prefix string) string {
	w.t.Helper()
	dir, err := os.MkdirTemp(w.root, prefix+"-")
	if err != nil {
		w.t.Fatal(err)
	}
	return dir
}
