//go:build unix

package main

// Harness for the command-boundary tests of the installer, mingos-install.
//
// Releases. The intent's stand-in for GitHub (替身:「发布目录在一次性 git 仓里用
// `-buildvcs=true` 真编（副本不拷 `.git`、写死 `GIT_DIR`）」): every release is
// built from a copy of this module's working tree — non-test files only,
// hidden entries left out, because the working tree's .git may be a file
// pointing at the real repository — committed into a throw-away git
// repository whose GIT_DIR and GIT_WORK_TREE are named outright. A release
// directory holds the two bare programs, mingos_<goos>_<goarch> and
// mingos-install_<goos>_<goarch>, FORMAT holding "1\n" (intent 2026-12-18
// 「发布格式文件 `FORMAT` 只写一个数（最低读者版本，现为 1），列进 `SHA256SUMS`」: the
// format every release now has), and SHA256SUMS in the format of
// `shasum -a 256` ("<hex>  <name>\n"), FORMAT's line among them. Each variant is built once per test
// binary, when a test first asks for it; tests work on copies.
//
//   - A: the module as it is; B: A plus one comment line in the root's
//     main.go (intent:「提交一行根的改动、编好再敲 `mingos install`」), committed:
//     both programs carry another commit; C likewise, a third version.
//   - Programs that do not start right (intent 替身:「坏的发布物用改一个字节、截短、假
//     `--version` 程序造」): the module plus a file whose init() takes over
//     --version before main runs (exit 7, hang, a wrong program name, a wrong
//     commit), committed, so the build information is clean and agrees.
//   - The environment probe: both programs' --version append the environment
//     the kernel handed them to a log, then carry on as the real programs.
//   - The gate: a root whose --version waits on a named pipe the test holds,
//     then carries on as the real root.
//
// Worlds. Every test runs the installer against a fake home of its own
// (intent:「测试一律用临时的假家目录」「所有被测子进程的家目录、数据目录与缓存目录都指向测试
// 的临时目录」): HOME is the fake home and no XDG variable is set, so the
// programs base is <home>/.local/bin, the data base <home>/.local/share and
// the cache base <home>/.cache — the layout of the real machine. run refuses
// an environment whose HOME, XDG_DATA_HOME, XDG_CACHE_HOME or LOCALAPPDATA
// points outside the world. A furnished home holds a fake `agy` and a link
// in .local/bin, shell start-up files and another program's data directory,
// no mingos directory, as on the real machine (intent 替身:「里面放假的 `agy` 与假
// 的 shell 配置」); otherComponent adds another component's manifest.
//
// Contract read from the installer (machine output: stdout, exactly one
// JSON object, stderr silent). Field names and codes are fixed here; the
// intent names only on_path.
//   - every output: program "mingos-install", version, commit, modified
//   - --version: those four only are read
//   - --help: words[{name,description}], options[], exit_codes[{code,name}],
//     error_codes[{code,meaning,hint}], formats[{name,version}]
//   - install: outcome "installed" | "already_installed"; writes[] (as
//     for --dry-run; [] when this version is installed already);
//     source{path, from: "option" | "receipt"}; on_path (bool); path_hint
//     (string, non-empty when on_path is false); shadowed_by (absolute path
//     of a mingos earlier on PATH, absent or "" when none)
//   - install --dry-run: the outcome the real run would report, dry_run
//     true, writes[] (absolute paths it would write: files, the lock, and
//     every directory it would create)
//   - uninstall: outcome "uninstalled" | "already_uninstalled";
//     kept[{path,…}] (installed files left because they were changed);
//     source_present (bool: the recorded release directory still exists)
//   - errors: type "error", code, message, hint, details. Codes, grouped
//     by what the caller does next ([裁] 2026-12-16 00:51 ④): usage;
//     no_source (no record and no --from, or the release directory to take
//     from is not there; the hint names the directory to build);
//     release_damaged (SHA256SUMS does
//     not vouch for a file: a byte changed, its line missing, cut short);
//     release_unexpected (the build information is not what is expected,
//     or this platform's program is missing); release_wont_start (a
//     program's --version fails, hangs or names another program or commit);
//     target_not_ours (a path to take holds something it did not install);
//     word_claimed (another manifest claims install or uninstall); busy
//     (another install holds the lock past the bounded wait). Exit 2 for
//     usage, a code from help's exit_codes in 3–125 for the others. The
//     installer defines more codes of its own; the tests read one of them:
//     io_failed (a file it should write or remove could not be), whose
//     hint, once the manifest is gone, is the release directory's
//     installer with uninstall.
//     target_not_ours carries details{path, kind: "file" | "symlink"}: the
//     path in the way and what it is; word_claimed carries
//     details{word, component}: the word and the component claiming it.
//
// Assumptions the gates rest on, besides the intent's order ([裁] 2026-12-16
// ①②: the release is read inside the lock, read-only, before anything is
// written): SHA256SUMS is opened and read to its end of file (not judged by
// its size or file type first); a process waiting for the lock holds the
// lock file open while it waits.
//
// The install record is read and, for the preset interrupted states,
// written through the stub type receipt.Receipt (intent 替身:「预置状态是写测试的
// 人想出来的」): its shape is part of the contract.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	if shared.dir != "" {
		_ = os.RemoveAll(shared.dir)
	}
	os.Exit(code)
}

const moduleImportPath = "github.com/mingosx/mingos"

// plat is this machine's platform as release names spell it.
var plat = runtime.GOOS + "_" + runtime.GOARCH

// relName is program's file name in a release directory, for this machine
// (written out here, not taken from layout.ReleaseName).
func relName(program string) string { return program + "_" + plat }

const (
	rootProg      = "mingos"
	installerProg = "mingos-install"
	sumsName      = "SHA256SUMS"
	fmFormatName  = "FORMAT" // the release format's version, written out here
)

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
	once    sync.Once
	dir     string
	files   map[string][]byte // the module's non-test sources, by slash path
	err     error
	mu      sync.Mutex
	builds  map[string]*buildOnce
	counter int
}

type buildOnce struct {
	once sync.Once
	rel  release
	err  error
}

// release is a built release directory, read-only by convention: tests
// copy it (copyRelease) before they change or use it.
type release struct {
	dir    string
	commit string // the commit both programs were built from
	files  map[string][]byte
	tree   *tree // the committed copy it was built from
}

func setup(t testing.TB) {
	t.Helper()
	shared.once.Do(func() {
		shared.builds = map[string]*buildOnce{}
		shared.dir, shared.err = os.MkdirTemp("", "mingos-install-e2e-")
		if shared.err != nil {
			return
		}
		shared.files, shared.err = moduleSources(projectRoot(t))
	})
	if shared.err != nil {
		t.Fatalf("harness setup: %v", shared.err)
	}
}

// moduleSources reads every regular file of the working tree but test
// files and hidden entries (a .git file may point at the real repository).
func moduleSources(root string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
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

// goEnv is the environment of the go and git children of the harness.
func goEnv(dir string) []string {
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cache = filepath.Join(shared.dir, "gocache")
	}
	return []string{
		"PATH=" + filepath.Dir(goBin()) + ":" + filepath.Dir(gitBin()) + ":/usr/bin:/bin",
		"HOME=" + filepath.Join(dir, "gohome"),
		"GOCACHE=" + cache,
		"GOMODCACHE=" + filepath.Join(shared.dir, "modcache"),
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-buildvcs=false",
		"TMPDIR=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
}

// tree is one copy of the module in a throw-away git repository.
type tree struct {
	src    string
	env    []string
	commit string
}

// newTree writes the module's sources plus extra (slash path → content;
// for an existing path the content is appended when append is set) into a
// fresh directory and commits it, git pinned to that directory.
func newTree(name string, extra map[string]string, appendTo map[string]string) (*tree, error) {
	dir := filepath.Join(shared.dir, name)
	src := filepath.Join(dir, "src")
	for rel, data := range shared.files {
		target := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		content := slices.Clone(data)
		if a, ok := appendTo[rel]; ok {
			content = append(content, a...)
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return nil, err
		}
	}
	for rel, content := range extra {
		target := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "gohome"), 0o755); err != nil {
		return nil, err
	}
	tr := &tree{src: src, env: goEnv(dir)}
	if _, err := os.Lstat(filepath.Join(src, ".git")); err == nil {
		return nil, fmt.Errorf("the copy %s already holds a .git; refusing to run git there", src)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "release " + name}} {
		if _, err := tr.git(args...); err != nil {
			return nil, err
		}
	}
	c, err := tr.git("rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	tr.commit = c
	return tr, nil
}

func (tr *tree) git(args ...string) (string, error) {
	cmd := exec.Command(gitBin(), append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	cmd.Dir = tr.src
	cmd.Env = append(slices.Clone(tr.env), "GIT_DIR="+filepath.Join(tr.src, ".git"), "GIT_WORK_TREE="+tr.src)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// build compiles pkg (./root/cmd/mingos or ./install/cmd/mingos-install)
// into out, with -buildvcs=true unless vcs is false; extraEnv sets GOOS,
// GOARCH for a cross build. git stays pinned to the copy.
func (tr *tree) build(pkg, out string, vcs bool, extraEnv ...string) error {
	flag := "-buildvcs=true"
	if !vcs {
		flag = "-buildvcs=false"
	}
	cmd := exec.Command(goBin(), "build", flag, "-o", out, pkg)
	cmd.Dir = tr.src
	cmd.Env = append(append(slices.Clone(tr.env), "GIT_DIR="+filepath.Join(tr.src, ".git"), "GIT_WORK_TREE="+tr.src), extraEnv...)
	if o, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s %s: %v\n%s", flag, pkg, err, o)
	}
	return nil
}

const (
	rootPkg      = "./root/cmd/mingos"
	installerPkg = "./install/cmd/mingos-install"
)

// writeSums writes SHA256SUMS for every other file in dir, sorted, in the
// format of shasum -a 256.
func writeSums(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		if e.Name() == sumsName {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256(data), e.Name())
	}
	return os.WriteFile(filepath.Join(dir, sumsName), []byte(b.String()), 0o644)
}

func readDirFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		files[e.Name()] = data
	}
	return files, nil
}

// releaseFromTree builds both programs of tr into a release directory.
func releaseFromTree(name string, tr *tree) (release, error) {
	dir := filepath.Join(shared.dir, name, "release")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return release{}, err
	}
	if err := tr.build(rootPkg, filepath.Join(dir, relName(rootProg)), true); err != nil {
		return release{}, err
	}
	if err := tr.build(installerPkg, filepath.Join(dir, relName(installerProg)), true); err != nil {
		return release{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, fmFormatName), []byte("1\n"), 0o644); err != nil {
		return release{}, err
	}
	if err := writeSums(dir); err != nil {
		return release{}, err
	}
	files, err := readDirFiles(dir)
	return release{dir: dir, commit: tr.commit, files: files, tree: tr}, err
}

// clone copies the committed tree, its own .git directory with it, so that
// the clone sits at the same commit and can be changed without touching tr.
func (tr *tree) clone(name string) (*tree, error) {
	dir := filepath.Join(shared.dir, name)
	src := filepath.Join(dir, "src")
	err := filepath.WalkDir(tr.src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(tr.src, p)
		target := filepath.Join(src, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "gohome"), 0o755); err != nil {
		return nil, err
	}
	return &tree{src: src, env: goEnv(dir), commit: tr.commit}, nil
}

// probeLog is where the probe variants that report back write, below the
// shared build directory (baked into their source).
func probeLog(name string) string { return filepath.Join(shared.dir, "probe-"+name+".log") }

// versionTakeover is a file of package main whose init() takes over a
// --version call before main runs.
func versionTakeover(body string, imports ...string) string {
	return "package main\n\nimport (\n\t\"os\"\n" + func() string {
		var s string
		for _, i := range imports {
			s += "\t\"" + i + "\"\n"
		}
		return s
	}() + ")\n\nfunc init() {\n\tif len(os.Args) == 2 && os.Args[1] == \"--version\" {\n" + body + "\n\t}\n}\n"
}

const rawEnvSource = `
func probeRawEnv() string {
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile("/proc/self/environ")
		if err != nil {
			return "error: " + err.Error()
		}
		return strings.ReplaceAll(string(data), "\x00", " ")
	}
	out, err := exec.Command("/bin/ps", "-E", "-ww", "-o", "command=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return "error: " + err.Error()
	}
	return strings.ReplaceAll(string(out), "\n", " ")
}
`

const identityPrinter = `
func probeCommit() string {
	info, _ := debug.ReadBuildInfo()
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}
`

// variants: name → how to make its release.
var variants = map[string]func(name string) (release, error){
	"A": func(name string) (release, error) {
		tr, err := newTree(name, nil, nil)
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	},
	"B": func(name string) (release, error) {
		tr, err := newTree(name, nil, map[string]string{"root/cmd/mingos/main.go": "\n// One line changed for release B.\n"})
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	},
	"C": func(name string) (release, error) {
		tr, err := newTree(name, nil, map[string]string{"root/cmd/mingos/main.go": "\n// One line changed for release C.\n"})
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	},
	"probe-env": func(name string) (release, error) {
		probe := func(who string) string {
			body := fmt.Sprintf("\t\tif f, err := os.OpenFile(%q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {\n\t\t\t_, _ = f.WriteString(%q + probeRawEnv() + \"\\n\")\n\t\t\t_ = f.Close()\n\t\t}", probeLog(name), who+": ")
			return versionTakeover(body, "os/exec", "runtime", "strconv", "strings") + rawEnvSource
		}
		tr, err := newTree(name, map[string]string{
			"root/cmd/mingos/zz_probe.go":            probe("root"),
			"install/cmd/mingos-install/zz_probe.go": probe("installer"),
		}, nil)
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	},
	"root-exit": takeover("root/cmd/mingos", "\t\tos.Exit(7)"),
	// root-gate: while a named pipe sits at its gate path, --version first
	// reads that pipe to its end, then answers as the real root — a gate the
	// test holds while the installer runs the new root's --version on its
	// temporary file, inside the lock, between placing and renaming.
	"root-gate": func(name string) (release, error) {
		body := fmt.Sprintf("\t\tif fi, err := os.Stat(%q); err == nil && fi.Mode()&os.ModeNamedPipe != 0 {\n\t\t\tif f, err := os.Open(%q); err == nil {\n\t\t\t\t_, _ = io.Copy(io.Discard, f)\n\t\t\t\t_ = f.Close()\n\t\t\t}\n\t\t}", probeLog(name), probeLog(name))
		return takeover("root/cmd/mingos", body, "io")(name)
	},
	"root-hang": func(name string) (release, error) {
		body := fmt.Sprintf("\t\tif f, err := os.OpenFile(%q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {\n\t\t\t_, _ = f.WriteString(strconv.Itoa(os.Getpid()) + \"\\n\")\n\t\t\t_ = f.Close()\n\t\t}\n\t\tfor {\n\t\t\ttime.Sleep(time.Hour)\n\t\t}", probeLog(name))
		return takeover("root/cmd/mingos", body, "strconv", "time")(name)
	},
	"root-wrong-name": takeover("root/cmd/mingos",
		"\t\t_, _ = os.Stdout.WriteString(`{\"program\":\"mingos-other\",\"version\":\"0.1.0\",\"commit\":\"` + probeCommit() + `\",\"modified\":false}` + \"\\n\")\n\t\tos.Exit(0)",
		"runtime/debug"),
	"root-wrong-commit": takeover("root/cmd/mingos",
		"\t\t_, _ = os.Stdout.WriteString(`{\"program\":\"mingos\",\"version\":\"0.1.0\",\"commit\":\"0123456789abcdef0123456789abcdef01234567\",\"modified\":false}` + \"\\n\")\n\t\tos.Exit(0)"),
	"installer-exit": takeover("install/cmd/mingos-install", "\t\tos.Exit(7)"),
}

// takeover is a variant whose program in dir has --version replaced by body.
func takeover(dir, body string, imports ...string) func(string) (release, error) {
	return func(name string) (release, error) {
		src := versionTakeover(body, imports...)
		if slices.Contains(imports, "runtime/debug") {
			src += identityPrinter
		}
		tr, err := newTree(name, map[string]string{dir + "/zz_probe.go": src}, nil)
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	}
}

// built returns the master release of a variant, building it on first use.
func built(t testing.TB, name string) release {
	t.Helper()
	setup(t)
	mk, ok := variants[name]
	if !ok {
		t.Fatalf("harness: no release variant %q", name)
	}
	shared.mu.Lock()
	b := shared.builds[name]
	if b == nil {
		b = &buildOnce{}
		shared.builds[name] = b
	}
	shared.mu.Unlock()
	b.once.Do(func() { b.rel, b.err = mk(name) })
	if b.err != nil {
		t.Fatalf("building release %s: %v", name, b.err)
	}
	return b.rel
}

// single builds one program from a tree of A's sources in a way of its own
// (a dirty tree, no vcs, another platform) once, and returns its bytes.
var singles struct {
	mu sync.Mutex
	m  map[string]*singleOnce
}

type singleOnce struct {
	once sync.Once
	data []byte
	err  error
}

func single(t testing.TB, name string, mk func(dir string) (string, error)) []byte {
	t.Helper()
	setup(t)
	singles.mu.Lock()
	if singles.m == nil {
		singles.m = map[string]*singleOnce{}
	}
	s := singles.m[name]
	if s == nil {
		s = &singleOnce{}
		singles.m[name] = s
	}
	singles.mu.Unlock()
	s.once.Do(func() {
		dir := filepath.Join(shared.dir, "single-"+name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			s.err = err
			return
		}
		p, err := mk(dir)
		if err != nil {
			s.err = err
			return
		}
		s.data, s.err = os.ReadFile(p)
	})
	if s.err != nil {
		t.Fatalf("building %s: %v", name, s.err)
	}
	return s.data
}

// otherPlatform is a GOOS/GOARCH pair that is not this machine's.
func otherPlatform() (string, string) {
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		return "darwin", "arm64"
	}
	return "linux", "amd64"
}

// copyRelease copies a release directory into a fresh directory of t and
// returns its path; file modes are kept.
func copyRelease(t *testing.T, r release) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "release")
	copyDir(t, r.dir, dir)
	return dir
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), data, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
}

// ---------- worlds ----------

type world struct {
	t    *testing.T
	root string // the test's temporary root: every t.TempDir of this test, release copies included
	base string // everything of this world lies below it
	home string
	tmp  string // TMPDIR of the programs under test
	cwd  string
	aux  string // the test's own files: links, probes
}

func newWorld(t *testing.T) *world {
	t.Helper()
	setup(t)
	return newWorldIn(t, t.TempDir())
}

func newWorldIn(t *testing.T, base string) *world {
	t.Helper()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real // compare real paths: on macOS the temporary area sits behind /var -> /private/var
	}
	w := &world{t: t, root: filepath.Dir(base), base: base, home: filepath.Join(base, "home"), tmp: filepath.Join(base, "tmp"),
		cwd: filepath.Join(base, "cwd"), aux: filepath.Join(base, "aux")}
	for _, d := range []string{w.home, w.tmp, w.cwd, w.aux} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *world) with(t *testing.T) *world {
	c := *w
	c.t = t
	return &c
}

// The installer's places in this world, written out from the intent
// (怎么做「落点」), not taken from the code under test.
func (w *world) bin() string      { return filepath.Join(w.home, ".local", "bin") }
func (w *world) rootPath() string { return filepath.Join(w.bin(), "mingos") }
func (w *world) share() string    { return filepath.Join(w.home, ".local", "share") }
func (w *world) dataDir() string  { return filepath.Join(w.share(), "mingos") }
func (w *world) installerPath() string {
	return filepath.Join(w.dataDir(), "programs", "mingos-install")
}
func (w *world) components() string   { return filepath.Join(w.dataDir(), "components") }
func (w *world) manifestPath() string { return filepath.Join(w.components(), "install.json") }
func (w *world) receiptPath() string  { return filepath.Join(w.dataDir(), "install", "receipt.json") }
func (w *world) cacheDir() string     { return filepath.Join(w.home, ".cache", "mingos") }
func (w *world) lockPath() string     { return filepath.Join(w.cacheDir(), "install.lock") }
func (w *world) fixedRelease() string { return filepath.Join(w.cacheDir(), "release") }

// installed lists the three installed files, by role.
func (w *world) installed() map[receipt.Role]string {
	return map[receipt.Role]string{
		receipt.RoleRoot: w.rootPath(), receipt.RoleInstaller: w.installerPath(), receipt.RoleManifest: w.manifestPath(),
	}
}

// furnish gives the home the shape of the real machine (intent:「现在里面有一个
// `agy`」「`~/.local/share` 原本就有、里面有别的程序的目录」「`~/.local/share/mingos` 原本
// 不存在」): a fake agy and a link in .local/bin, shell start-up files,
// another program's data directory, no mingos directory.
func (w *world) furnish() {
	w.t.Helper()
	w.writeFile(filepath.Join(w.bin(), "agy"), "#!/bin/sh\necho agy\n", 0o755)
	w.symlink("/bin/echo", filepath.Join(w.bin(), "echo-link"))
	// Another program's file whose name starts with the installer's
	// temporary name for the root (intent 弃了的「按前缀清临时文件（会误删 `~/.local/bin`
	// 里别人恰好同前缀的文件）」): a prefix match takes it, the one fixed name does not.
	if b := w.bystander(); b != "" {
		w.writeFile(b, "not the installer's\n", 0o644)
	}
	for _, rc := range []string{".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile"} {
		w.writeFile(filepath.Join(w.home, rc), "export PATH=\"$HOME/bin:$PATH\"\n", 0o644)
	}
	w.writeFile(filepath.Join(w.share(), "otherapp", "data.txt"), "another program's data\n", 0o644)
}

// bystander is that file's path; "" while TempName gives nothing.
func (w *world) bystander() string {
	if tmp := layout.TempName(w.rootPath()); tmp != "" {
		return tmp + ".agy"
	}
	return ""
}

// otherComponent puts another component's manifest into the components
// directory, so that the installer's data directory is there before it.
func (w *world) otherComponent() {
	w.t.Helper()
	w.writeFile(filepath.Join(w.components(), "other.json"),
		`{"min_reader_version": 1, "min_writer_version": 1, "program": "/bin/echo", "words": [{"name": "other", "description": "another component"}]}`, 0o644)
}

func (w *world) writeFile(p, content string, mode fs.FileMode) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) writeBytes(p string, data []byte, mode fs.FileMode) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, mode); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) symlink(target, p string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		w.t.Fatal(err)
	}
}

// env is the environment of a program under test: PATH (by default with
// .local/bin on it, as on the real machine), HOME, TMPDIR, plus extra.
func (w *world) env(extra ...string) []string {
	return append([]string{"PATH=" + w.bin() + ":/usr/bin:/bin", "HOME=" + w.home, "TMPDIR=" + w.tmp}, extra...)
}

// withPath is env with PATH replaced.
func (w *world) withPath(path string, extra ...string) []string {
	return append([]string{"PATH=" + path, "HOME=" + w.home, "TMPDIR=" + w.tmp}, extra...)
}

// ---------- running ----------

type result struct {
	stdout, stderr []byte
	code           int
	args           []string
}

type runOpts struct {
	stdin   io.Reader
	stdout  *os.File      // instead of a buffer
	timeout time.Duration // default 60 s
	dir     string        // working directory; default the world's cwd
}

// proc is a program under test started in the background.
type proc struct {
	cmd     *exec.Cmd
	out     bytes.Buffer
	errb    bytes.Buffer
	done    chan struct{}
	waitErr error
	args    []string
}

// checkEnv refuses an environment that would let a program under test
// reach a home, data or cache directory outside the world.
func (w *world) checkEnv(env []string) {
	w.t.Helper()
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA":
			if v != "" && !strings.HasPrefix(v, w.base+string(filepath.Separator)) {
				w.t.Fatalf("harness: %s=%s points outside the test's world %s", k, v, w.base)
			}
		}
	}
}

func (w *world) start(o runOpts, bin string, env []string, args ...string) *proc {
	w.t.Helper()
	w.checkEnv(env)
	p := &proc{done: make(chan struct{}), args: args}
	p.cmd = exec.Command(bin, args...)
	p.cmd.Env = env
	p.cmd.Dir = w.cwd
	if o.dir != "" {
		p.cmd.Dir = o.dir
	}
	p.cmd.Stdin = o.stdin
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// A child the program under test leaves behind may hold its output
	// pipes; Wait returns this long after the program itself has ended.
	p.cmd.WaitDelay = 5 * time.Second
	if o.stdout != nil {
		p.cmd.Stdout = o.stdout
	} else {
		p.cmd.Stdout = &p.out
	}
	p.cmd.Stderr = &p.errb
	if err := p.cmd.Start(); err != nil {
		w.t.Fatalf("start %s %q: %v", bin, args, err)
	}
	go func() {
		p.waitErr = p.cmd.Wait()
		close(p.done)
	}()
	w.t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
			<-p.done
		}
	})
	return p
}

func (p *proc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// wait waits for p within limit; past it the whole process group is killed
// and the test fails.
func (p *proc) wait(t *testing.T, limit time.Duration) result {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(limit):
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		<-p.done
		t.Fatalf("%q did not end within %s (its process group was killed)\nstdout: %s\nstderr: %s", p.args, limit, p.out.Bytes(), p.errb.Bytes())
	}
	r := result{stdout: p.out.Bytes(), stderr: p.errb.Bytes(), args: p.args}
	var exit *exec.ExitError
	switch {
	case errors.As(p.waitErr, &exit):
		r.code = exit.ExitCode()
	case p.waitErr != nil:
		t.Fatalf("%q: %v", p.args, p.waitErr)
	}
	return r
}

// kill ends p with SIGKILL (the process alone, as a crash would: what it
// started is left running) and waits for it, bounded.
func (p *proc) kill(t *testing.T) {
	t.Helper()
	_ = p.cmd.Process.Signal(syscall.SIGKILL)
	select {
	case <-p.done:
	case <-time.After(30 * time.Second):
		t.Fatalf("%q did not end within 30 s of SIGKILL", p.args)
	}
}

func (w *world) runWith(o runOpts, bin string, env []string, args ...string) result {
	w.t.Helper()
	limit := o.timeout
	if limit == 0 {
		limit = 60 * time.Second
	}
	return w.start(o, bin, env, args...).wait(w.t, limit)
}

func (w *world) run(bin string, env []string, args ...string) result {
	w.t.Helper()
	return w.runWith(runOpts{}, bin, env, args...)
}

// installer is the release's own installer program in dir.
func installerIn(dir string) string { return filepath.Join(dir, relName(installerProg)) }

// firstInstall runs the release's installer the way the intent's first
// install does (`<发布目录>/mingos-install_<plat> install --from <发布目录>`) and
// requires it to succeed.
func (w *world) firstInstall(dir string) result {
	w.t.Helper()
	outside := snapshotWith(true, w.tmp, w.cwd, dir)
	r := w.run(installerIn(dir), w.env(), "install", "--from", dir)
	w.sameAs(outside, snapshotWith(true, w.tmp, w.cwd, dir), "the install wrote into its TMPDIR, its working directory or the release directory")
	r.outcome(w.t, "installed")
	return r
}

// ---------- reading the output ----------

func (r result) one(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	if len(r.stderr) != 0 {
		t.Errorf("%q: stderr not silent: %q", r.args, r.stderr)
	}
	s := strings.TrimSuffix(string(r.stdout), "\n")
	if s == "" || strings.Contains(s, "\n") {
		t.Fatalf("%q: stdout is not exactly one line holding one JSON object (exit %d): %q\nstderr: %s", r.args, r.code, r.stdout, r.stderr)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		t.Fatalf("%q: stdout is not a JSON object: %v: %q", r.args, err, s)
	}
	return obj
}

func str(t *testing.T, obj map[string]json.RawMessage, key string) string {
	t.Helper()
	var s string
	if raw, ok := obj[key]; !ok || json.Unmarshal(raw, &s) != nil {
		t.Errorf("field %q missing or not a string in %s", key, mustJSON(obj))
	}
	return s
}

func flag(t *testing.T, obj map[string]json.RawMessage, key string) bool {
	t.Helper()
	var b bool
	if raw, ok := obj[key]; !ok || json.Unmarshal(raw, &b) != nil {
		t.Errorf("field %q missing or not a boolean in %s", key, mustJSON(obj))
	}
	return b
}

func field[T any](t *testing.T, obj map[string]json.RawMessage, key string) T {
	t.Helper()
	var v T
	raw, ok := obj[key]
	if !ok {
		t.Fatalf("field %q missing in %s", key, mustJSON(obj))
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("field %q: %v: %s", key, err, raw)
	}
	return v
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// identity checks the four identity fields every output of the installer
// carries, for a build of commit.
func identity(t *testing.T, obj map[string]json.RawMessage, commit string) {
	t.Helper()
	if p := str(t, obj, "program"); p != installerProg {
		t.Errorf("program %q; want %s", p, installerProg)
	}
	if v := str(t, obj, "version"); v == "" {
		t.Errorf("version is empty")
	}
	if c := str(t, obj, "commit"); c != commit {
		t.Errorf("commit %q; want %q, the commit the installer was built from", c, commit)
	}
	if m := strings.TrimSpace(string(obj["modified"])); m != "false" {
		t.Errorf("modified %s; want false for a build from a clean tree", obj["modified"])
	}
}

// outcome checks r is a success with the given outcome and returns it.
func (r result) outcome(t *testing.T, want string) map[string]json.RawMessage {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("%q exited %d; want 0 with outcome %s\nstdout: %s\nstderr: %s", r.args, r.code, want, r.stdout, r.stderr)
	}
	obj := r.one(t)
	if o := str(t, obj, "outcome"); o != want {
		t.Errorf("%q: outcome %q; want %q\n%s", r.args, o, want, r.stdout)
	}
	return obj
}

// errorObject checks r is the installer's error object with code, exiting
// 2 for usage and a registered failure code otherwise.
func (r result) errorObject(t *testing.T, code string) map[string]json.RawMessage {
	t.Helper()
	obj := r.one(t)
	if typ := str(t, obj, "type"); typ != "error" {
		t.Errorf("%q: type %q; want error\n%s", r.args, typ, r.stdout)
	}
	if c := str(t, obj, "code"); c != code {
		t.Errorf("%q: error code %q; want %q\n%s", r.args, c, code, r.stdout)
	}
	if p := str(t, obj, "program"); p != installerProg {
		t.Errorf("%q: program %q; want %s", r.args, p, installerProg)
	}
	if code == "usage" {
		if r.code != 2 {
			t.Errorf("%q: exit %d; want 2 for a usage error", r.args, r.code)
		}
	} else {
		r.exitsRegisteredFailure(t)
	}
	return obj
}

var helped struct {
	once  sync.Once
	doc   map[string]json.RawMessage
	codes []int
	err   string
}

// installerHelp is the help document of release A's installer.
func installerHelp(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	rel := built(t, "A")
	helped.once.Do(func() {
		// Its world lies in the shared build directory, not in this test's
		// temporary root, which a caller may be comparing around this call.
		w := newWorldIn(t, filepath.Join(shared.dir, "help-world"))
		r := w.run(installerIn(rel.dir), w.env(), "--help")
		if r.code != 0 {
			helped.err = fmt.Sprintf("mingos-install --help exited %d\n%s%s", r.code, r.stdout, r.stderr)
			return
		}
		if err := json.Unmarshal(bytes.TrimSpace(r.stdout), &helped.doc); err != nil {
			helped.err = fmt.Sprintf("mingos-install --help: %v: %s", err, r.stdout)
			return
		}
		var table []struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(helped.doc["exit_codes"], &table)
		for _, c := range table {
			if c.Code >= 3 && c.Code <= 125 {
				helped.codes = append(helped.codes, c.Code)
			}
		}
	})
	if helped.err != "" {
		t.Fatal(helped.err)
	}
	return helped.doc
}

func (r result) exitsRegisteredFailure(t *testing.T) {
	t.Helper()
	installerHelp(t)
	if len(helped.codes) == 0 {
		t.Fatalf("mingos-install --help lists no exit code in 3–125; a runtime error has nothing registered to exit with")
	}
	if !slices.Contains(helped.codes, r.code) {
		t.Errorf("%q: exit %d; want a registered runtime code from help (%v)\nstdout: %s", r.args, r.code, helped.codes, r.stdout)
	}
}

// rootRun runs the installed root.
func (w *world) rootRun(env []string, args ...string) result {
	w.t.Helper()
	return w.run(w.rootPath(), env, args...)
}

// rootVersion runs `mingos --version` through the installed root and
// returns the commit it reports, requiring a clean build of a real root.
func (w *world) rootVersion() string {
	w.t.Helper()
	r := w.rootRun(w.env(), "--version")
	if r.code != 0 {
		w.t.Fatalf("mingos --version exited %d; want 0\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	obj := r.one(w.t)
	if p := str(w.t, obj, "program"); p != "mingos" {
		w.t.Errorf("mingos --version: program %q; want mingos", p)
	}
	if m := strings.TrimSpace(string(obj["modified"])); m != "false" {
		w.t.Errorf("mingos --version: modified %s; want false", obj["modified"])
	}
	return str(w.t, obj, "commit")
}

type helpWord struct {
	Name      string `json:"name"`
	Component string `json:"component"`
}

// rootHelp runs `mingos --help` and returns its words and broken manifests.
func (w *world) rootHelp() ([]helpWord, []json.RawMessage) {
	w.t.Helper()
	r := w.rootRun(w.env(), "--help")
	if r.code != 0 {
		w.t.Fatalf("mingos --help exited %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	obj := r.one(w.t)
	return field[[]helpWord](w.t, obj, "words"), field[[]json.RawMessage](w.t, obj, "broken")
}

// ---------- files ----------

func sha(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func (w *world) read(p string) []byte {
	w.t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		w.t.Fatalf("read %s: %v", p, err)
	}
	return data
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// ident is a file's identity: device and inode.
func ident(t *testing.T, p string) string {
	t.Helper()
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatalf("lstat %s: %v", p, err)
	}
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("dev=%d ino=%d", st.Dev, st.Ino)
}

func (w *world) readReceipt() receipt.Receipt {
	w.t.Helper()
	var r receipt.Receipt
	data := w.read(w.receiptPath())
	if err := json.Unmarshal(data, &r); err != nil {
		w.t.Fatalf("the install record %s: %v\n%s", w.receiptPath(), err, data)
	}
	return r
}

func (w *world) writeReceipt(r receipt.Receipt) {
	w.t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		w.t.Fatal(err)
	}
	w.writeBytes(w.receiptPath(), data, 0o644)
}

// hasVersion checks that the three installed files are those of release
// rel (the root and the installer byte for byte) and the record says so,
// with nothing in flight.
func (w *world) hasVersion(rel release) {
	w.t.Helper()
	if got := w.read(w.rootPath()); !bytes.Equal(got, rel.files[relName(rootProg)]) {
		w.t.Errorf("%s is not the root of release %s", w.rootPath(), rel.commit)
	}
	if got := w.read(w.installerPath()); !bytes.Equal(got, rel.files[relName(installerProg)]) {
		w.t.Errorf("%s is not the installer of release %s", w.installerPath(), rel.commit)
	}
	rc := w.readReceipt()
	if rc.Commit != rel.commit || rc.Pending != nil {
		w.t.Errorf("install record: commit %q, pending %+v; want commit %q and nothing in flight", rc.Commit, rc.Pending, rel.commit)
	}
	if c := w.rootVersion(); c != rel.commit {
		w.t.Errorf("mingos --version reports commit %q; want %q", c, rel.commit)
	}
}

// noTempFiles checks no temporary file of the installer is left beside any
// of its targets.
func (w *world) noTempFiles() {
	w.t.Helper()
	for _, p := range append(slices.Collect(mapValues(w.installed())), w.receiptPath()) {
		if tmp := layout.TempName(p); tmp != "" && exists(tmp) {
			w.t.Errorf("temporary file %s is left behind", tmp)
		}
	}
}

func mapValues[K comparable, V any](m map[K]V) func(func(V) bool) {
	return func(yield func(V) bool) {
		for _, v := range m {
			if !yield(v) {
				return
			}
		}
	}
}

// snapshot records every entry below the roots: kind, permissions and
// identity; for files also the modification time and content hash, for
// links the target. Directories carry no time: adding and removing an entry
// moves it, so an install that rightly adds files changes them.
func snapshot(roots ...string) map[string]string { return snapshotWith(false, roots...) }

// snapshotWith is snapshot, with each directory's modification time too
// when dirTimes is set: a file written and removed again in a directory
// shows there, and nowhere else.
func snapshotWith(dirTimes bool, roots ...string) map[string]string {
	s := map[string]string{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					s[p] = "error: " + err.Error()
				}
				return nil
			}
			info, err := os.Lstat(p)
			if err != nil {
				s[p] = "error: " + err.Error()
				return nil
			}
			st := info.Sys().(*syscall.Stat_t)
			v := fmt.Sprintf("%s dev=%d ino=%d", info.Mode().String(), st.Dev, st.Ino)
			switch {
			case info.Mode()&fs.ModeSymlink != 0:
				target, _ := os.Readlink(p)
				v += " -> " + target
			case info.Mode().IsRegular():
				data, _ := os.ReadFile(p)
				v += " " + info.ModTime().String() + " " + sha(data)
			case dirTimes && info.IsDir():
				v += " " + info.ModTime().String()
			}
			s[p] = v
			return nil
		})
	}
	return s
}

func (w *world) snap() map[string]string { return snapshot(w.home) }

// snapAll covers every place a program under test is given a path to: the
// test's whole temporary root — the home, TMPDIR, the working directory,
// and the release copies (copyRelease puts them there too).
func (w *world) snapAll() map[string]string { return snapshot(w.root) }

// snapStrict is snapAll with directory times: for the calls that must write
// nothing at all, not even a file they remove again.
func (w *world) snapStrict() map[string]string { return snapshotWith(true, w.root) }

// without drops the given paths from a snapshot.
func without(s map[string]string, paths ...string) map[string]string {
	out := map[string]string{}
	for k, v := range s {
		if !slices.Contains(paths, k) {
			out[k] = v
		}
	}
	return out
}

// sameDir reports whether two spellings name the same directory (a
// recorded or echoed path may be the given one or its real path).
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// hasOpen reports whether process pid has file p open: lsof on macOS, the
// process's descriptor links on Linux. A process waiting for a file lock
// holds the lock file open while it waits.
func hasOpen(t *testing.T, pid int, p string) bool {
	t.Helper()
	if runtime.GOOS == "linux" {
		fds, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
		for _, fd := range fds {
			if target, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, fd.Name())); err == nil && target == p {
				return true
			}
		}
		return false
	}
	out, _ := exec.Command("/usr/sbin/lsof", "-a", "-p", fmt.Sprint(pid), "-Fn").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimPrefix(line, "n") == p && strings.HasPrefix(line, "n") {
			return true
		}
	}
	return false
}

// withoutLock drops the lock file and the directories above it up to the
// home from a snapshot ([裁] 2026-12-16 00:51 ②: the side lock is the one
// thing a refusal and an uninstall may leave; --dry-run may not).
func (w *world) withoutLock(s map[string]string) map[string]string {
	out := map[string]string{}
	skip := map[string]bool{w.lockPath(): true}
	for d := filepath.Dir(w.lockPath()); d != w.home && len(d) > len(w.home); d = filepath.Dir(d) {
		skip[d] = true
	}
	for k, v := range s {
		if !skip[k] {
			out[k] = v
		}
	}
	return out
}

// sameButLock compares two snapshots taken around a run, leaving out the
// side lock file and those of its directories this run made for it ([裁]
// 2026-12-16 00:51 ②), and — when it made one — the time of the directory
// it made it in, which making it moves; that directory's kind, permissions
// and identity, and every other directory above the lock that was there
// before, are compared like everything else.
func (w *world) sameButLock(before, after map[string]string, what string) {
	w.t.Helper()
	b, a := without(before, w.lockPath()), without(after, w.lockPath())
	// [裁] (测试员交回⑤): the lock file made in a directory that was there
	// moves that directory's time too.
	if _, was := before[w.lockPath()]; !was {
		if _, made := after[w.lockPath()]; made {
			if d := filepath.Dir(w.lockPath()); before[d] != "" && after[d] != "" {
				b[d], a[d] = timeless(b[d]), timeless(a[d])
			}
		}
	}
	for d := filepath.Dir(w.lockPath()); d != w.home && len(d) > len(w.home); d = filepath.Dir(d) {
		if _, was := before[d]; was {
			continue
		}
		delete(a, d)
		if parent := filepath.Dir(d); before[parent] != "" {
			if _, made := after[d]; made {
				b[parent], a[parent] = timeless(b[parent]), timeless(a[parent])
			}
		}
	}
	w.sameAs(b, a, what)
}

// timeless drops a directory entry's time from its snapshot value, keeping
// kind, permissions and identity.
func timeless(v string) string {
	f := strings.Fields(v)
	if len(f) > 3 {
		f = f[:3]
	}
	return strings.Join(f, " ")
}

// noStrayEntries checks that the directories the installer writes in hold
// nothing new since s0 but its own files: whatever names an implementation
// gives its temporary files, none is left.
func (w *world) noStrayEntries(s0 map[string]string) {
	w.t.Helper()
	own := map[string]bool{w.receiptPath(): true}
	for _, p := range w.installed() {
		own[p] = true
	}
	for _, dir := range []string{w.bin(), filepath.Dir(w.installerPath()), w.components(), filepath.Dir(w.receiptPath())} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if _, was := s0[p]; !was && !own[p] {
				w.t.Errorf("%s is left in %s: not one of the installer's files, and not there before", e.Name(), dir)
			}
		}
	}
}

// diff lists what differs between two snapshots, one line each.
func diff(before, after map[string]string) []string {
	var out []string
	for k, v := range before {
		switch a, ok := after[k]; {
		case !ok:
			out = append(out, "removed "+k)
		case a != v:
			out = append(out, "changed "+k+": "+v+" => "+a)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			out = append(out, "added "+k)
		}
	}
	sort.Strings(out)
	return out
}

func (w *world) sameAs(before, after map[string]string, what string) {
	w.t.Helper()
	if d := diff(before, after); len(d) > 0 {
		w.t.Errorf("%s:\n  %s", what, strings.Join(d, "\n  "))
	}
}

// caseInsensitive reports whether dir's file system folds case: a file
// made there is found under its upper-case name.
func caseInsensitive(t *testing.T, dir string) bool {
	t.Helper()
	p := filepath.Join(dir, "case-probe")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	_, err := os.Lstat(filepath.Join(dir, "CASE-PROBE"))
	return err == nil
}

// ---------- gates ----------

// fifoGate is a release file replaced by a named pipe: the program that
// opens it for reading blocks there until the test lets it through — the
// controlled gate of 测试标准 4.2, not a sleep.
type fifoGate struct {
	path    string
	content []byte
	w       *os.File
}

func newFifoGate(t *testing.T, path string) *fifoGate {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	return newFifoAt(t, path, content)
}

// newFifoAt makes a named pipe at path (where nothing is) serving content,
// removed again when the test ends.
func newFifoAt(t *testing.T, path string, content []byte) *fifoGate {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	g := &fifoGate{path: path, content: content}
	t.Cleanup(func() {
		g.close()
		_ = os.Remove(path)
	})
	return g
}

// waitReader returns once p has opened the pipe for reading; it fails the
// test when p ends first or limit passes. The write end it opened is kept,
// so the reader sees no end of file until the test decides.
func (g *fifoGate) waitReader(t *testing.T, p *proc, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		// O_CLOEXEC: a raw open is inherited by every process started after
		// it, which would keep the pipe's write end open past release and the
		// reader from ever seeing its end.
		fd, err := syscall.Open(g.path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if err == nil {
			if err := syscall.SetNonblock(fd, false); err != nil {
				t.Fatal(err)
			}
			g.w = os.NewFile(uintptr(fd), g.path)
			return
		}
		if !errors.Is(err, syscall.ENXIO) {
			t.Fatalf("opening the gate %s for writing: %v", g.path, err)
		}
		if p.exited() {
			r := p.wait(t, time.Second)
			t.Fatalf("%q ended (exit %d) without opening %s for reading\nstdout: %s\nstderr: %s", p.args, r.code, g.path, r.stdout, r.stderr)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%q did not open %s for reading within %s", p.args, g.path, limit)
		}
		time.Sleep(10 * time.Millisecond) // polling for an event, not waiting for time
	}
}

// writePart writes the first n bytes through the open write end.
func (g *fifoGate) writePart(t *testing.T, n int) {
	t.Helper()
	if _, err := g.w.Write(g.content[:n]); err != nil {
		t.Fatalf("writing into the gate: %v", err)
	}
}

// release lets the waiting reader through with the whole content, then
// puts a regular file with that content where the pipe was: the reader
// that opened the pipe reads the content once and its end, and every later
// open finds an ordinary file. The gate decides when, never what is read.
func (g *fifoGate) release(t *testing.T) {
	t.Helper()
	tmp := g.path + ".gate-released"
	if err := os.WriteFile(tmp, g.content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, g.path); err != nil {
		t.Fatalf("replacing the gate %s by a regular file: %v", g.path, err)
	}
	if _, err := g.w.Write(g.content); err != nil {
		t.Fatalf("writing into the gate: %v", err)
	}
	_ = g.w.Close()
	g.w = nil
}

func (g *fifoGate) close() {
	if g.w != nil {
		_ = g.w.Close()
	}
}

// pidsIn reads the process ids a probe wrote, one per line.
func pidsIn(t *testing.T, p string) []int {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var pids []int
	for _, line := range strings.Fields(string(data)) {
		var pid int
		if _, err := fmt.Sscanf(line, "%d", &pid); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func killPids(pids []int) {
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
