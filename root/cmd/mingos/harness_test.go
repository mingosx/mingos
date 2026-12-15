//go:build unix

package main

// Harness for the command-boundary tests of the root.
//
// The root is built once per test binary, with -buildvcs=true, from a copy
// of this module's non-test sources committed into a throw-away git
// repository: so the commit it carries is known (that repository's HEAD)
// and stamping never runs git in the real repository. A fake component is
// built next to it from its own throw-away module.
//
// Every run gets a world of its own: a fake home, a data base
// (XDG_DATA_HOME) holding mingos/components, a TMPDIR, and a log the fake
// component appends one JSON line to each time it starts. The harness
// checks after every run of the root that nothing changed under the fake
// home, the data base, TMPDIR or the working directory it ran in — not a
// file added, removed, rewritten or replaced (identity, not only content)
// — the root keeps no state (intent:「不带持久状态」). A write to a path
// outside these (an absolute /tmp path, say) is not seen here; that is left
// to code review.
//
// Contract read from the root (machine output, stdout, one JSON object):
//   - --version: {version, commit}
//   - --help:    {version, commit, components_dir{path,source,…},
//     words[{name,description,component}], broken[{file,problem}],
//     conflicts[{word,components}], exit_codes[{code,name}],
//     formats[{name,version}]}
//   - errors:    {type:"error", code, message, hint, details, version, commit}

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	"time"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	if built.dir != "" {
		_ = os.RemoveAll(built.dir)
	}
	os.Exit(code)
}

const moduleImportPath = "github.com/mingosx/mingos"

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

var built struct {
	once   sync.Once
	dir    string
	mingos string // the root, built with -buildvcs=true from a clean tree
	dirty  string // the same, built from the tree with one uncommitted change
	novcs  string // the same source, built with -buildvcs=false
	fake   string // the fake component
	commit string // HEAD of the copy the root was built from
	err    error
}

// goEnv is the environment of the go and git children of the harness.
func goEnv(dir string) []string {
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		cache = filepath.Join(dir, "gocache")
	}
	return []string{
		"PATH=" + filepath.Dir(goBin()) + ":" + filepath.Dir(gitBin()) + ":/usr/bin:/bin",
		"HOME=" + filepath.Join(dir, "home"),
		"GOCACHE=" + cache,
		"GOMODCACHE=" + filepath.Join(dir, "modcache"),
		// -buildvcs=false unless a build says otherwise: stamping runs git
		// status in whatever repository the go command sits in, and that
		// rewrites the real repository's index (review r3 M1).
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-buildvcs=false",
		"TMPDIR=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
}

// fakeSource is the fake component: it appends what it saw to $FAKE_LOG,
// prints one line to stdout and exits with $FAKE_EXIT. Besides os.Environ
// — which Go builds with duplicate keys dropped, the first one kept — it
// records the environment exactly as the kernel handed it over, duplicates
// included (review r4 M1): /proc/self/environ on Linux, ps -E on macOS
// (measured 2026-12-15, Go 1.27.4: a process started with D=new X=1
// D=stale shows "D=new X=1 D=stale" there and only D=new in os.Environ).
const fakeSource = `package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func rawEnv() string {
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
	return string(out)
}

func main() {
	rec := map[string]any{"pid": os.Getpid(), "args": os.Args[1:], "env": os.Environ(), "rawenv": rawEnv()}
	if p := os.Getenv("FAKE_LOG"); p != "" {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			os.Exit(99)
		}
		_ = json.NewEncoder(f).Encode(rec)
		_ = f.Close()
	}
	os.Stdout.WriteString("fake-out\n")
	code, _ := strconv.Atoi(os.Getenv("FAKE_EXIT"))
	os.Exit(code)
}
`

func binaries(t testing.TB) {
	t.Helper()
	built.once.Do(func() { built.err = build(projectRoot(t)) })
	if built.err != nil {
		t.Fatalf("building the root: %v", built.err)
	}
}

func build(root string) error {
	dir, err := os.MkdirTemp("", "mingos-root-e2e-")
	if err != nil {
		return err
	}
	built.dir = dir
	env := goEnv(dir)
	for _, d := range []string{"home", "modcache", "bin", "fake"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return err
		}
	}
	// The copy: every file of the working tree, committed or not, but test
	// files and hidden entries (review r2 M5: what the root embeds must come
	// along). Hidden files stay out too: the working tree's .git may be a
	// file pointing at the real repository, and git run in the copy would
	// then commit there.
	src := filepath.Join(dir, "src")
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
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
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(rel, "_test.go") || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		target := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return err
	}
	run := func(wd string, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = wd, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	// git is pinned to the copy's own repository: GIT_DIR and
	// GIT_WORK_TREE name it outright, so no .git found by walking up can
	// take its place.
	gitEnv := append(slices.Clone(env), "GIT_DIR="+filepath.Join(src, ".git"), "GIT_WORK_TREE="+src)
	git := func(args ...string) (string, error) {
		cmd := exec.Command(gitBin(), append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Dir, cmd.Env = src, gitEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := os.Lstat(filepath.Join(src, ".git")); err == nil {
		return fmt.Errorf("the copy %s already holds a .git; refusing to run git there", src)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "copy"}} {
		if _, err := git(args...); err != nil {
			return err
		}
	}
	if built.commit, err = git("rev-parse", "HEAD"); err != nil {
		return err
	}
	built.mingos = filepath.Join(dir, "bin", "mingos")
	if _, err := run(src, goBin(), "build", "-buildvcs=true", "-o", built.mingos, "./root/cmd/mingos"); err != nil {
		return err
	}
	// The same tree with one uncommitted change: R10 — the root says when
	// it was built from a modified tree.
	if err := os.WriteFile(filepath.Join(src, "uncommitted.txt"), []byte("a change\n"), 0o644); err != nil {
		return err
	}
	built.dirty = filepath.Join(dir, "bin", "mingos-dirty")
	if _, err := run(src, goBin(), "build", "-buildvcs=true", "-o", built.dirty, "./root/cmd/mingos"); err != nil {
		return err
	}
	built.novcs = filepath.Join(dir, "bin", "mingos-novcs")
	if _, err := run(src, goBin(), "build", "-buildvcs=false", "-o", built.novcs, "./root/cmd/mingos"); err != nil {
		return err
	}
	fake := filepath.Join(dir, "fake")
	if err := os.WriteFile(filepath.Join(fake, "go.mod"), []byte("module fake.invalid/comp\n\ngo 1.27\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(fake, "main.go"), []byte(fakeSource), 0o644); err != nil {
		return err
	}
	built.fake = filepath.Join(dir, "bin", "fakecomp")
	_, err = run(fake, goBin(), "build", "-buildvcs=false", "-o", built.fake, ".")
	return err
}

// ---------- worlds ----------

type world struct {
	t    *testing.T
	home string // fake HOME
	data string // XDG_DATA_HOME
	tmp  string // TMPDIR of the root
	cwd  string // the root's working directory
	aux  string // scripts, copies, logs: outside what the root may not change
	log  string // the fake component's log
}

func newWorld(t *testing.T) *world {
	t.Helper()
	binaries(t)
	base := t.TempDir()
	w := &world{t: t, home: filepath.Join(base, "home"), data: filepath.Join(base, "data"),
		tmp: filepath.Join(base, "tmp"), cwd: filepath.Join(base, "cwd"), aux: filepath.Join(base, "aux")}
	w.log = filepath.Join(w.aux, "fake.log")
	for _, d := range []string{w.home, w.data, w.tmp, w.cwd, w.aux} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// with is w bound to t: a subtest reports through its own t (FailNow on a
// parent from a subtest is a harness crash, not a red).
func (w *world) with(t *testing.T) *world {
	c := *w
	c.t = t
	return &c
}

func (w *world) components() string { return filepath.Join(w.data, "mingos", "components") }

func (w *world) writeManifest(name, content string) {
	w.t.Helper()
	if err := os.MkdirAll(w.components(), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.components(), name), []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func manifestJSON(program string, words ...string) string {
	ws := make([]string, len(words))
	for i, word := range words {
		ws[i] = fmt.Sprintf(`{"name": %q, "description": "%s does things"}`, word, word)
	}
	return fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": [%s]}`,
		contract.FormatVersion, contract.FormatVersion, program, strings.Join(ws, ", "))
}

// manifest writes <component>.json pointing at program and claiming words.
func (w *world) manifest(component, program string, words ...string) {
	w.writeManifest(component+".json", manifestJSON(program, words...))
}

// env is the root's environment: what a shell gives it, the world's
// directories, the fake's log, plus extra (later entries win in the test's
// reading; the root sees them all, in order).
func (w *world) env(extra ...string) []string {
	return append([]string{
		"PATH=/usr/bin:/bin", "HOME=" + w.home, "XDG_DATA_HOME=" + w.data, "TMPDIR=" + w.tmp,
		"FAKE_LOG=" + w.log,
	}, extra...)
}

type result struct {
	stdout, stderr []byte
	code           int
	pid            int
}

// run starts the root with args and env and waits for it (20 s at most:
// a loop that is never stopped is killed and reported). Afterwards nothing
// may have changed under home, data or tmp.
func (w *world) run(env []string, args ...string) result {
	w.t.Helper()
	before := w.snapshot()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, built.mingos, args...)
	cmd.Env = env
	cmd.Dir = w.cwd
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Start()
	if err != nil {
		w.t.Fatalf("start mingos: %v", err)
	}
	r := result{pid: cmd.Process.Pid}
	err = cmd.Wait()
	if ctx.Err() != nil {
		w.t.Fatalf("mingos %q did not end within 20s (killed)\nstdout: %s\nstderr: %s", args, out.Bytes(), errb.Bytes())
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		w.t.Fatalf("mingos %q: %v", args, err)
	}
	r.stdout, r.stderr = out.Bytes(), errb.Bytes()
	if after := w.snapshot(); !maps2Equal(before, after) {
		w.t.Errorf("mingos %q changed files it must not touch (it keeps no state):\nbefore %v\nafter  %v", args, before, after)
	}
	return r
}

// snapshot lists every entry under home, data, tmp and cwd with its mode,
// identity (device and inode), modification time and content hash.
func (w *world) snapshot() map[string]string {
	s := map[string]string{}
	for _, root := range []string{w.home, w.data, w.tmp, w.cwd} {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				s[p] = "error: " + err.Error()
				return nil
			}
			info, err := d.Info()
			if err != nil {
				s[p] = "error: " + err.Error()
				return nil
			}
			v := info.Mode().String() + " " + info.ModTime().String()
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				v += fmt.Sprintf(" dev=%d ino=%d", st.Dev, st.Ino)
			}
			if info.Mode().IsRegular() {
				data, _ := os.ReadFile(p)
				h := sha256.Sum256(data)
				v += " " + hex.EncodeToString(h[:8])
			}
			s[p] = v
			return nil
		})
	}
	return s
}

func maps2Equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// ---------- reading the output ----------

// one parses stdout as exactly one JSON object on one line; stderr must be
// empty (machine mode: stderr stays silent).
func (r result) one(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	if len(r.stderr) != 0 {
		t.Errorf("stderr not silent: %q", r.stderr)
	}
	s := strings.TrimSuffix(string(r.stdout), "\n")
	if s == "" || strings.Contains(s, "\n") {
		t.Fatalf("stdout is not exactly one line holding one JSON object (exit %d): %q", r.code, r.stdout)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		t.Fatalf("stdout is not a JSON object: %v: %q", err, s)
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

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// carriesIdentity: every machine output of the root carries its version,
// the commit it was built from and whether that tree had changes (intent:
// 「机读输出…带根的版本与内建提交号」; R10), and says it comes from the root —
// a component's own output after the forward could look alike (plan 第 1
// 样「带根的版本与一个标明是根报的字段」: "program": "mingos").
func carriesIdentity(t *testing.T, obj map[string]json.RawMessage) {
	t.Helper()
	if p := str(t, obj, "program"); p != "mingos" {
		t.Errorf("program %q; want mingos, marking the output as the root's", p)
	}
	if m := strings.TrimSpace(string(obj["modified"])); m != "false" {
		t.Errorf("modified %s; want false for a root built from a clean tree", obj["modified"])
	}
	if v := str(t, obj, "version"); v != version {
		t.Errorf("version %q; want the constant %q", v, version)
	}
	if c := str(t, obj, "commit"); c != built.commit {
		t.Errorf("commit %q; want %q, the commit the root was built from", c, built.commit)
	}
}

// errorObject checks r is the root's error object with the given code,
// carrying the root's identity, and returns it.
func (r result) errorObject(t *testing.T, code string) map[string]json.RawMessage {
	t.Helper()
	obj := r.one(t)
	if typ := str(t, obj, "type"); typ != "error" {
		t.Errorf("type %q; want error", typ)
	}
	if c := str(t, obj, "code"); c != code {
		t.Errorf("error code %q; want %q\n%s", c, code, r.stdout)
	}
	carriesIdentity(t, obj)
	return obj
}

// help runs mingos --help in w and returns the parsed object.
func (w *world) help(env []string) map[string]json.RawMessage {
	w.t.Helper()
	r := w.run(env, "--help")
	if r.code != 0 {
		w.t.Fatalf("mingos --help exited %d; want 0\n%s%s", r.code, r.stdout, r.stderr)
	}
	return r.one(w.t)
}

type helpWord struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Component   string `json:"component"`
}

type helpBroken struct {
	File    string `json:"file"`
	Problem string `json:"problem"`
}

func decode[T any](t *testing.T, obj map[string]json.RawMessage, key string) T {
	t.Helper()
	var v T
	raw, ok := obj[key]
	if !ok {
		t.Fatalf("help has no %q field: %s", key, mustJSON(obj))
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("help field %q: %v: %s", key, err, raw)
	}
	return v
}

var failures struct {
	once  sync.Once
	codes []int
}

// failureCodes are the codes in 3–125 the root's own help lists: a runtime
// error must exit with one of them (「退登记的运行期码」; 开发标准 3.2).
func failureCodes(t *testing.T) []int {
	t.Helper()
	failures.once.Do(func() {
		w := newWorld(t)
		h := w.help(w.env())
		var table []struct {
			Code int    `json:"code"`
			Name string `json:"name"`
		}
		if raw, ok := h["exit_codes"]; ok {
			_ = json.Unmarshal(raw, &table)
		}
		for _, c := range table {
			if c.Code >= 3 && c.Code <= 125 {
				failures.codes = append(failures.codes, c.Code)
			}
		}
	})
	if len(failures.codes) == 0 {
		t.Fatalf("mingos --help lists no exit code in 3–125 under exit_codes; a runtime error has nothing registered to exit with")
	}
	return failures.codes
}

// exitCodeNamed is the code help lists under name; -1 when there is none.
func exitCodeNamed(t *testing.T, name string) int {
	t.Helper()
	w := newWorld(t)
	var table []struct {
		Code int    `json:"code"`
		Name string `json:"name"`
	}
	if raw, ok := w.help(w.env())["exit_codes"]; ok {
		_ = json.Unmarshal(raw, &table)
	}
	for _, c := range table {
		if c.Name == name {
			return c.Code
		}
	}
	return -1
}

func (r result) exitsRegisteredFailure(t *testing.T) {
	t.Helper()
	if codes := failureCodes(t); !slices.Contains(codes, r.code) {
		t.Errorf("exit %d; want a registered runtime code from help (%v)\n%s%s", r.code, codes, r.stdout, r.stderr)
	}
}

// ---------- the fake component's log ----------

type start struct {
	Pid    int      `json:"pid"`
	Args   []string `json:"args"`
	Env    []string `json:"env"`    // os.Environ: duplicate keys dropped, first kept
	RawEnv string   `json:"rawenv"` // the environment as handed over, space-separated, duplicates included
}

// rawCount counts the entries of key in a start's raw environment.
func (s start) rawCount(key string) int { return strings.Count(" "+s.RawEnv, " "+key+"=") }

func (w *world) starts() []start {
	w.t.Helper()
	data, err := os.ReadFile(w.log)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	var out []start
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var s start
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			w.t.Fatalf("fake log line %q: %v", line, err)
		}
		out = append(out, s)
	}
	return out
}

func (w *world) resetLog() { _ = os.Remove(w.log) }

// envValues returns every value env holds for key, in order.
func envValues(env []string, key string) []string {
	var out []string
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			out = append(out, v)
		}
	}
	return out
}

// closedPipe returns the write end of a pipe whose read end is already
// closed: every write to it fails with a broken pipe.
func closedPipe(t *testing.T) *os.File {
	t.Helper()
	r, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	t.Cleanup(func() { _ = wr.Close() })
	return wr
}
