package main

// The releases every system's tests install, built once from a copy of this
// module committed into a throw-away git repository: the installer takes only
// programs that carry the commit of a clean tree. The Unix tests' homes are in
// harness_test.go, the Windows ones' in script_windows_test.go.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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
	if dir, err := buildDir(); err == nil {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

// buildDir holds everything built here.
var buildDir = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "mingos-install-e2e-") })

const (
	rootProg      = "mingos"
	installerProg = "mingos-install"
	sumsName      = "SHA256SUMS"
	formatName    = "FORMAT"
)

// relName is program's file name in a release for this machine, written out
// here, not taken from the code under test.
func relName(program string) string {
	name := program + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// projectRoot is the checkout, three directories up.
func projectRoot() (string, error) { return filepath.Abs(filepath.Join("..", "..", "..")) }

// release is a built release, read-only by convention: tests change copies.
type release struct {
	dir    string
	commit string // the commit both programs were built from
	files  map[string][]byte
}

// releases are built when first asked for. Each is this module with something
// added to the end of a file, there before or not.
var releases = map[string]func() (release, error){
	"A": builder("A", "", ""),
	"B": builder("B", "root/cmd/mingos/main.go", "\n// One line changed for release B.\n"),
	// Only running this root tells that it does not start.
	"root-exit": builder("root-exit", "root/cmd/mingos/exit.go", `package main

import "os"

func init() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(7)
	}
}
`),
}

func builder(name, path, more string) func() (release, error) {
	return sync.OnceValues(func() (release, error) { return build(name, path, more) })
}

func built(t *testing.T, name string) release {
	t.Helper()
	r, err := releases[name]()
	if err != nil {
		t.Fatalf("building release %s: %v", name, err)
	}
	return r
}

func build(name, path, more string) (release, error) {
	top, err := buildDir()
	if err != nil {
		return release{}, err
	}
	root, err := projectRoot()
	if err != nil {
		return release{}, err
	}
	src, out := filepath.Join(top, name, "src"), filepath.Join(top, name, "release")
	if err := errors.Join(copySources(root, src), os.MkdirAll(out, 0o755)); err != nil {
		return release{}, err
	}
	if path != "" {
		f, err := os.OpenFile(filepath.Join(src, filepath.FromSlash(path)), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return release{}, err
		}
		_, err = f.WriteString(more)
		if err := errors.Join(err, f.Close()); err != nil {
			return release{}, err
		}
	}
	commit := ""
	for _, args := range [][]string{
		{"git", "init", "-q"}, {"git", "add", "-A"},
		{"git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", name},
		{"go", "build", "-buildvcs=true", "-o", filepath.Join(out, relName(rootProg)), "./root/cmd/mingos"},
		{"go", "build", "-buildvcs=true", "-o", filepath.Join(out, relName(installerProg)), "./install/cmd/mingos-install"},
		{"git", "rev-parse", "HEAD"},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = src
		// git is told its repository: walking up it could find the real one.
		// go has no home to keep its module cache in.
		cmd.Env = append(os.Environ(), "GIT_DIR="+filepath.Join(src, ".git"), "GIT_WORK_TREE="+src,
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GOMODCACHE="+filepath.Join(top, "mod"), "GOTOOLCHAIN=local")
		said, err := cmd.CombinedOutput()
		if err != nil {
			return release{}, fmt.Errorf("%q: %v\n%s", args, err, said)
		}
		commit = strings.TrimSpace(string(said))
	}
	if err := errors.Join(os.WriteFile(filepath.Join(out, formatName), []byte("1\n"), 0o644), writeSums(out)); err != nil {
		return release{}, err
	}
	files, err := readFiles(out)
	return release{dir: out, commit: commit, files: files}, err
}

// copySources copies what the programs are built from: every file but tests
// and what is hidden (.git may be a file naming the real repository).
func copySources(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		switch {
		case rel != "." && strings.HasPrefix(d.Name(), "."):
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case strings.HasSuffix(rel, "_test.go"):
			return nil
		}
		data, err := os.ReadFile(p)
		return errors.Join(err, os.WriteFile(target, data, 0o644))
	})
}

func readFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		data, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		files[e.Name()], err = data, errors.Join(err, rerr)
	}
	return files, err
}

// writeSums writes SHA256SUMS for every other file in dir, as shasum -a 256
// does.
func writeSums(dir string) error {
	files, err := readFiles(dir)
	delete(files, sumsName)
	sums := ""
	for _, name := range slices.Sorted(maps.Keys(files)) {
		sums += sha(files[name]) + "  " + name + "\n"
	}
	return errors.Join(err, os.WriteFile(filepath.Join(dir, sumsName), []byte(sums), 0o644))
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

func sha(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
