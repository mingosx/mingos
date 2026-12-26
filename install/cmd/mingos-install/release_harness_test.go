package main

// The part of the harness every system shares: a release directory built
// from a copy of this module in a throw-away git repository (harness_test.go
// says how and why). The Unix tests' worlds are in harness_test.go, the
// Windows ones' in script_windows_test.go.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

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
// (written out here, not taken from the code under test).
func relName(program string) string { return program + "_" + plat + exeSuffix }

// exeSuffix ends a program's file name on this system.
var exeSuffix = map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]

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
	env := []string{
		"PATH=" + strings.Join([]string{filepath.Dir(goBin()), filepath.Dir(gitBin()), "/usr/bin", "/bin"}, string(filepath.ListSeparator)),
		"HOME=" + filepath.Join(dir, "gohome"),
		"GOCACHE=" + cache,
		"GOMODCACHE=" + filepath.Join(shared.dir, "modcache"),
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-buildvcs=false",
		"TMPDIR=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
	}
	if runtime.GOOS == "windows" {
		env = append(env, "TEMP="+os.TempDir(), "TMP="+os.TempDir(), "SystemRoot="+os.Getenv("SystemRoot"),
			"USERPROFILE="+filepath.Join(dir, "gohome"), "LOCALAPPDATA="+filepath.Join(dir, "gohome"))
	}
	return env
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

// writeFile is os.WriteFile while no process is started: one forked with
// the file open for writing holds it open until its own exec, and Linux
// refuses to start a program that anyone has open for writing — the tests
// here run in parallel, and write programs they then start.
func writeFile(p string, data []byte, mode fs.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(p, data, mode)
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
	// root-exit: the module plus a file whose init() ends --version with 7
	// before main runs, committed, so only running the root tells.
	"root-exit": func(name string) (release, error) {
		tr, err := newTree(name, map[string]string{"root/cmd/mingos/zz_exit.go": `package main

import "os"

func init() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(7)
	}
}
`}, nil)
		if err != nil {
			return release{}, err
		}
		return releaseFromTree(name, tr)
	},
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

func sha(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
