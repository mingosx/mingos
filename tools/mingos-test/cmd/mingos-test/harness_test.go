//go:build unix

package main

// Harness for the command-boundary tests of mingos-test.
//
// Every test here starts the real entry program as a separate process (it
// is built once per test binary from this module's source) against a sample
// project: a throw-away Go module copied from testdata/samples into a
// per-test temporary directory, given a go.mod whose replace directive
// points at this module (so the samples' TestMain can go through
// shared/testseal), and committed into its own git repository.
//
// The entry gets the variables a real shell gives it — a home (a fake one,
// a per-run temp dir) and no XDG_* variables — and the
// harness checks after every run that nothing was written into it except
// Go's own build cache and telemetry at their default locations ([补] 19:19).
// A plain run may record below the cache base, which in that fake home is
// $HOME/.cache/mingos/test; samples made here never get one, because their
// go.mod replace leads outside their repository and such a run records
// nothing (runrecord_test.go's file comment). Loosen that rule and every
// green run here writes into the fake home and fails this check.
//
// Contract this file reads (the machine output of mingos-test, JSON Lines
// on stdout):
//   - every line is one JSON object with a string field "type";
//   - exactly one terminal line, type "summary" or "error", and it is last;
//   - when there is more than one line, the first is type "start" carrying
//     non-empty "version" and "run_id";
//   - stderr stays empty.
// Summary fields read: scope{tiers,full,named}, command, commit, seed,
// parallelism, duration_ms, fingerprint, gocache{path,source},
// counts{selected,passed,failed,unprocessed}, outcomes[{package,test,
// outcome,reason,tier}], platform_excluded[{package,test}],
// out_of_scope[{package,test,tier}]. outcome is one of "pass" (processed,
// good), "fail" (processed, bad), "unprocessed".
// Help (stdout not a terminal): one JSON object with options[{name}] and
// exit_codes[{code}].

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

const moduleImportPath = "github.com/mingosx/mingos"

var (
	shared struct {
		once  sync.Once
		dir   string // removed in TestMain after the run
		cache string // GOCACHE shared by the build and most entry runs
		bin   string // the built entry program
		err   error
	}
)

func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	if shared.dir != "" {
		_ = os.RemoveAll(shared.dir)
	}
	os.Exit(code)
}

// ---------- locating things ----------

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
func goDir() string  { return filepath.Dir(goBin()) }

func childPath() string { return goDir() + ":/usr/bin:/bin" }

// entryBin builds the entry once per test binary.
func entryBin(t testing.TB) string {
	t.Helper()
	shared.once.Do(func() {
		dir, err := os.MkdirTemp("", "mingos-test-e2e-")
		if err != nil {
			shared.err = err
			return
		}
		shared.dir = dir
		shared.cache = filepath.Join(dir, "gocache")
		shared.bin = filepath.Join(dir, "bin", "mingos-test")
		// -buildvcs=false: stamping runs git status, which rewrites .git/index
		// of his repository (code review r6; [裁] 20:03).
		cmd := exec.Command(goBin(), "build", "-buildvcs=false", "-o", shared.bin, "./tools/mingos-test/cmd/mingos-test")
		cmd.Dir = projectRoot(t)
		cmd.Env = []string{
			"PATH=" + childPath(),
			"GOCACHE=" + shared.cache,
			"GOTOOLCHAIN=local",
			"GOPROXY=off",
			"TMPDIR=" + os.TempDir(),
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			shared.err = fmt.Errorf("go build mingos-test: %v\n%s", err, out)
		}
	})
	if shared.err != nil {
		t.Fatalf("building the entry: %v", shared.err)
	}
	return shared.bin
}

// ---------- samples ----------

type sample struct {
	dir    string // module root of the copy
	module string // its module path
}

// newSample copies testdata/samples/<name> into a fresh temp dir, writes its
// go.mod (replace → this module), writes the generated files gen (path
// relative to the sample → content), and commits everything to a new git
// repository.
func newSample(t *testing.T, name string, gen map[string]string) *sample {
	t.Helper()
	src := filepath.Join(projectRoot(t), "tools", "mingos-test", "cmd", "mingos-test", "testdata", "samples", name)
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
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
		t.Fatalf("copy sample %s: %v", name, err)
	}
	s := &sample{dir: dst, module: "sample.invalid/" + name}
	gomod := fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire %s v0.0.0\n\nreplace %s => %s\n",
		s.module, moduleImportPath, moduleImportPath, strconv.Quote(projectRoot(t)))
	s.write(t, "go.mod", gomod)
	for p, content := range gen {
		s.write(t, p, content)
	}
	s.git(t, "init", "-q")
	s.git(t, "add", "-A")
	s.git(t, "commit", "-q", "-m", "sample")
	return s
}

func (s *sample) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(s.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s *sample) git(t *testing.T, args ...string) string {
	t.Helper()
	// No background housekeeping: it would change .git after the commit
	// returns and look like the entry wrote into the project.
	pre := []string{"-C", s.dir, "-c", "gc.auto=0", "-c", "maintenance.auto=false"}
	cmd := exec.Command(gitBin(), append(pre, args...)...)
	cmd.Env = []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + t.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=sample", "GIT_AUTHOR_EMAIL=sample@sample.invalid",
		"GIT_COMMITTER_NAME=sample", "GIT_COMMITTER_EMAIL=sample@sample.invalid",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// pkg is the import path of one package of the sample.
func (s *sample) pkg(rel string) string { return s.module + "/" + rel }

// genConst renders a generated _test.go file holding string constants.
func genConst(pkg string, kv ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\n// Generated by the outer test at run time.\nconst (\n", pkg)
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, "\t%s = %s\n", kv[i], strconv.Quote(kv[i+1]))
	}
	b.WriteString(")\n")
	return b.String()
}

// ---------- running the entry ----------

type runSpec struct {
	dir   string            // working directory (sample root)
	args  []string          // arguments after the program name
	env   map[string]string // added to / overriding the default environment; "" value removes
	noEnv bool              // start from an empty environment instead of the default one
}

type result struct {
	exitCode int
	signaled bool
	signal   syscall.Signal
	stdout   []byte
	stderr   []byte
	elapsed  time.Duration
	home     string // the fake home given to the entry

	lines    []map[string]json.RawMessage
	terminal json.RawMessage // the terminal line, raw
	termType string
}

func defaultEnv(t *testing.T, home string) map[string]string {
	return map[string]string{
		"PATH":    childPath(),
		"HOME":    home,
		"GOCACHE": shared.cache,
		"GOPROXY": "off",
		"TMPDIR":  t.TempDir(),
	}
}

func envList(m map[string]string) []string {
	var out []string
	for k, v := range m {
		if v == "" {
			continue
		}
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out
}

// startEntry starts the entry in its own process group and returns the
// command plus the environment it got.
func startEntry(t *testing.T, spec runSpec, home string) (*exec.Cmd, map[string]string) {
	t.Helper()
	bin := entryBin(t)
	env := map[string]string{}
	if !spec.noEnv {
		env = defaultEnv(t, home)
	}
	for k, v := range spec.env {
		env[k] = v
	}
	cmd := exec.Command(bin, spec.args...)
	cmd.Dir = spec.dir
	cmd.Env = envList(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, env
}

func waitStatus(err error, cmd *exec.Cmd) (code int, signaled bool, sig syscall.Signal) {
	if cmd.ProcessState == nil {
		return -1, false, 0
	}
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if ok && ws.Signaled() {
		return -1, true, ws.Signal()
	}
	return cmd.ProcessState.ExitCode(), false, 0
}

// runEntry runs the entry in machine mode, checks the JSON Lines contract
// and that the fake home stayed empty, and returns the parsed result.
func runEntry(t *testing.T, spec runSpec) *result {
	t.Helper()
	r := runEntryRaw(t, spec)
	checkMachine(t, r)
	return r
}

func runEntryRaw(t *testing.T, spec runSpec) *result {
	t.Helper()
	home := t.TempDir()
	cmd, env := startEntry(t, spec, home)
	before := snapshotTree(t, spec.dir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start entry: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("entry %v did not finish within 4 minutes; killed its process group\nstdout:\n%s\nstderr:\n%s", spec.args, stdout.Bytes(), stderr.Bytes())
	}
	r := &result{stdout: stdout.Bytes(), stderr: stderr.Bytes(), elapsed: time.Since(start), home: home}
	r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
	assertLeftNothing(t, env, home, spec.dir, before)
	return r
}

// assertLeftNothing bundles the three leak checks every way of ending a run
// must pass: the fake home (except Go's own cache and telemetry), the
// project tree, and the run's own temporary area (TMPDIR, fresh per run).
// Test standard 3.2「泄漏按单次运行的速率定罪」「每建必登记…退出时照着清」, 5.3.
func assertLeftNothing(t *testing.T, env map[string]string, home, dir string, before map[string]string) {
	t.Helper()
	assertHomeUntouched(t, home, env)
	assertTreeUnchanged(t, dir, before)
	if tmp := env["TMPDIR"]; tmp != "" {
		if entries, err := os.ReadDir(tmp); err == nil && len(entries) > 0 {
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("the run left %v in its temporary area %s", names, tmp)
		}
	}
}

// snapshotTree records every directory under dir (presence only) and
// every file with its size, mode and modification time.
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			snap[p] = "dir" // presence only; directory times churn
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		snap[p] = fmt.Sprintf("%d %v %d", info.Size(), info.Mode(), info.ModTime().UnixNano())
		return nil
	})
	return snap
}

// Test standard 5.3「不碰被测对象」; the real repository lives inside his
// home, so「家目录一个文件都不多」covers the worktree too: after a run the
// project tree (and its .git) is exactly as before.
func assertTreeUnchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	after := snapshotTree(t, dir)
	var diff []string
	for p, v := range after {
		if w, ok := before[p]; !ok {
			diff = append(diff, "added "+p)
		} else if w != v {
			diff = append(diff, "changed "+p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			diff = append(diff, "removed "+p)
		}
	}
	if len(diff) > 0 {
		slices.Sort(diff)
		if len(diff) > 10 {
			diff = append(diff[:10], "…")
		}
		t.Errorf("the run changed the project tree %s: %v", dir, diff)
	}
}

// Intent [补] 19:19:「跑完一趟，除 Go 自己的编译缓存与遥测外，假家目录下没有新文件」.
// Every run gives the entry a fresh fake home. Oracle for "Go's own cache
// and telemetry": Go itself — `go env GOCACHE GOTELEMETRYDIR` evaluated with
// the same HOME and XDG variables the entry got. Anything else in the fake
// home (other than the directories leading to those two) is a stray write.
func assertHomeUntouched(t *testing.T, home string, env map[string]string) {
	t.Helper()
	var found []string
	_ = filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if p != home {
			found = append(found, p)
		}
		return nil
	})
	if len(found) == 0 {
		return
	}
	allowed := goOwnDirs(t, home, env)
	if env["GOCACHE"] != "" {
		// The caller gave GOCACHE: Go's default cache in the home is then a
		// stray write too; only telemetry stays allowed.
		allowed = allowed[1:]
	}
	var stray []string
	for _, p := range found {
		ok := false
		for _, root := range allowed {
			if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) ||
				strings.HasPrefix(root, p+string(filepath.Separator)) {
				ok = true
				break
			}
		}
		if !ok {
			stray = append(stray, p)
		}
	}
	if len(stray) > 0 {
		if len(stray) > 10 {
			stray = append(stray[:10], "…")
		}
		t.Errorf("the entry or its go children wrote into the fake home %s outside Go's own cache and telemetry %v: %v", home, allowed, stray)
	}
}

// goOwnDirs asks Go where its default build cache and telemetry live for
// this home. GOCACHE is deliberately left out of the query environment so
// the answer is the default location.
func goOwnDirs(t *testing.T, home string, env map[string]string) []string {
	t.Helper()
	cmd := exec.Command(goBin(), "env", "GOCACHE", "GOTELEMETRYDIR")
	q := []string{"PATH=" + childPath(), "HOME=" + home, "GOTOOLCHAIN=local"}
	for _, k := range []string{"XDG_CACHE_HOME", "XDG_CONFIG_HOME"} {
		if v := env[k]; v != "" {
			q = append(q, k+"="+v)
		}
	}
	cmd.Env = q
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env GOCACHE GOTELEMETRYDIR: %v", err)
	}
	var dirs []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			dirs = append(dirs, l)
		}
	}
	if len(dirs) != 2 {
		t.Fatalf("go env GOCACHE GOTELEMETRYDIR gave %q", out)
	}
	return dirs
}

// Intent:「首行运行身份与程序版本、中间进度、末行唯一的终态汇总」——「输出每行一个 JSON 对象、
// 恰一个终态事件、stderr 静默」. Applied to every machine-mode run.
func checkMachine(t *testing.T, r *result) {
	t.Helper()
	if len(r.stderr) != 0 {
		t.Errorf("machine mode: stderr is not silent:\n%s", r.stderr)
	}
	raw := strings.Split(strings.TrimRight(string(r.stdout), "\n"), "\n")
	if len(r.stdout) == 0 {
		t.Fatalf("machine mode: no output on stdout (exit %d, signaled %v)", r.exitCode, r.signaled)
	}
	terminals := 0
	for i, line := range raw {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("machine mode: stdout line %d is not a JSON object: %v\n%s", i+1, err, line)
		}
		var typ string
		if err := json.Unmarshal(obj["type"], &typ); err != nil || typ == "" {
			t.Fatalf("machine mode: stdout line %d has no string \"type\": %s", i+1, line)
		}
		r.lines = append(r.lines, obj)
		if typ == "summary" || typ == "error" {
			terminals++
			if i != len(raw)-1 {
				t.Errorf("machine mode: terminal line %d (%s) is not the last line", i+1, typ)
			}
			r.terminal = json.RawMessage(line)
			r.termType = typ
		}
	}
	if terminals != 1 {
		t.Fatalf("machine mode: %d terminal lines (summary/error); want exactly 1\n%s", terminals, r.stdout)
	}
	if r.termType == "summary" && len(raw) < 2 {
		t.Errorf("machine mode: a summary must follow a start line; got a lone summary")
	}
	if len(raw) > 1 {
		first := r.lines[0]
		var typ, version, runID string
		_ = json.Unmarshal(first["type"], &typ)
		_ = json.Unmarshal(first["version"], &version)
		_ = json.Unmarshal(first["run_id"], &runID)
		if typ != "start" || version == "" || runID == "" {
			t.Errorf("machine mode: first line must be type \"start\" with version and run_id; got %s", raw[0])
		}
	}
}

func (r *result) startVersion(t *testing.T) string {
	t.Helper()
	if len(r.lines) < 2 {
		t.Fatalf("no start line")
	}
	var v string
	_ = json.Unmarshal(r.lines[0]["version"], &v)
	return v
}

// ---------- summary ----------

type outcome struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
	Tier    int    `json:"tier"`
}

type summary struct {
	Scope struct {
		Tiers []int    `json:"tiers"`
		Full  bool     `json:"full"`
		Named []string `json:"named"`
	} `json:"scope"`
	Command     json.RawMessage `json:"command"`
	Commit      string          `json:"commit"`
	Seed        json.RawMessage `json:"seed"`
	Parallelism int             `json:"parallelism"`
	DurationMS  *float64        `json:"duration_ms"`
	Fingerprint string          `json:"fingerprint"`
	GoCache     struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"gocache"`
	Counts struct {
		Selected    int `json:"selected"`
		Passed      int `json:"passed"`
		Failed      int `json:"failed"`
		Unprocessed int `json:"unprocessed"`
	} `json:"counts"`
	Outcomes         []outcome `json:"outcomes"`
	PlatformExcluded []outcome `json:"platform_excluded"`
	OutOfScope       []outcome `json:"out_of_scope"`
}

func (r *result) summary(t *testing.T) *summary {
	t.Helper()
	if r.termType != "summary" {
		t.Fatalf("terminal line is %q, want a summary:\n%s", r.termType, r.terminal)
	}
	var s summary
	if err := json.Unmarshal(r.terminal, &s); err != nil {
		t.Fatalf("summary does not decode: %v\n%s", err, r.terminal)
	}
	// Counts must agree with the per-item outcomes they summarise.
	n := map[string]int{}
	for _, o := range s.Outcomes {
		n[o.Outcome]++
	}
	if s.Counts.Selected != len(s.Outcomes) || s.Counts.Passed != n["pass"] ||
		s.Counts.Failed != n["fail"] || s.Counts.Unprocessed != n["unprocessed"] {
		t.Errorf("counts %+v disagree with outcomes %+v", s.Counts, s.Outcomes)
	}
	return &s
}

func (s *summary) find(test string) (outcome, bool) {
	for _, o := range s.Outcomes {
		if o.Test == test {
			return o, true
		}
	}
	return outcome{}, false
}

func (s *summary) findIn(pkg, test string) (outcome, bool) {
	for _, o := range s.Outcomes {
		if o.Package == pkg && o.Test == test {
			return o, true
		}
	}
	return outcome{}, false
}

func (s *summary) mustOutcomeIn(t *testing.T, pkg, test, want string) outcome {
	t.Helper()
	o, ok := s.findIn(pkg, test)
	if !ok {
		t.Errorf("%s.%s has no outcome; outcomes: %+v", pkg, test, s.Outcomes)
		return o
	}
	if o.Outcome != want {
		t.Errorf("%s.%s outcome = %q (reason %q); want %q", pkg, test, o.Outcome, o.Reason, want)
	}
	return o
}

func listed(list []outcome, pkg, test string) bool {
	for _, o := range list {
		if o.Package == pkg && o.Test == test {
			return true
		}
	}
	return false
}

func (s *summary) mustOutcome(t *testing.T, test, want string) outcome {
	t.Helper()
	o, ok := s.find(test)
	if !ok {
		t.Errorf("%s has no outcome; outcomes: %+v", test, s.Outcomes)
		return o
	}
	if o.Outcome != want {
		t.Errorf("%s outcome = %q (reason %q); want %q", test, o.Outcome, o.Reason, want)
	}
	return o
}

func rawString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

// ---------- help and exit codes ----------

type helpDoc struct {
	Options []struct {
		Name string `json:"name"`
	} `json:"options"`
	ExitCodes []struct {
		Code int `json:"code"`
	} `json:"exit_codes"`
}

func readHelp(t *testing.T, args ...string) helpDoc {
	t.Helper()
	r := runEntryRaw(t, runSpec{dir: t.TempDir(), args: args})
	if r.exitCode != 0 {
		t.Fatalf("%v: exit %d (signaled %v); want 0\nstdout:\n%s\nstderr:\n%s", args, r.exitCode, r.signaled, r.stdout, r.stderr)
	}
	if len(r.stderr) != 0 {
		t.Errorf("%v: machine-mode help must keep stderr silent; got:\n%s", args, r.stderr)
	}
	var h helpDoc
	dec := json.NewDecoder(bytes.NewReader(r.stdout))
	if err := dec.Decode(&h); err != nil {
		t.Fatalf("%v: stdout is not one JSON help object: %v\n%s", args, err, r.stdout)
	}
	if dec.More() {
		t.Errorf("%v: more than one JSON value on stdout", args)
	}
	if len(h.Options) == 0 || len(h.ExitCodes) == 0 {
		t.Fatalf("%v: help lists %d options and %d exit codes; want both non-empty\n%s", args, len(h.Options), len(h.ExitCodes), r.stdout)
	}
	return h
}

// Intent:「一条都没处理完时退登记的失败码（不是 0、1、2）」; dev standard 3.2: 3–125,
// listed in the code table that the self-description carries.
func assertRegisteredFailure(t *testing.T, r *result) {
	t.Helper()
	if r.signaled {
		t.Fatalf("entry was killed by %v; want a registered failure exit code", r.signal)
	}
	if r.exitCode < 3 || r.exitCode > 125 {
		t.Fatalf("exit %d; want a registered failure code in 3–125 (not 0, 1, 2)\nterminal: %s", r.exitCode, r.terminal)
	}
	h := readHelp(t, "--help")
	for _, c := range h.ExitCodes {
		if c.Code == r.exitCode {
			return
		}
	}
	t.Errorf("exit %d is not in the code table %+v", r.exitCode, h.ExitCodes)
}

// ---------- processes ----------

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// readPids waits (bounded) for a "pid pid" file and returns the numbers.
func readPids(t *testing.T, path string, within time.Duration) []int {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.HasSuffix(string(data), "\n") {
			var pids []int
			for _, f := range strings.Fields(string(data)) {
				n, err := strconv.Atoi(f)
				if err != nil {
					t.Fatalf("pid file %s: %q", path, data)
				}
				pids = append(pids, n)
			}
			return pids
		}
		if time.Now().After(deadline) {
			t.Fatalf("pid file %s did not appear within %v", path, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// assertAllGone fails if any pid is still alive a few seconds later; it
// kills leftovers so this test does not leak them either.
func assertAllGone(t *testing.T, pids []int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var alive []int
		for _, p := range pids {
			if pidAlive(p) {
				alive = append(alive, p)
			}
		}
		if len(alive) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, p := range alive {
				_ = syscall.Kill(p, syscall.SIGKILL)
			}
			t.Errorf("processes %v (test binary and its grandchild) still alive after the run; want the whole process group collected", alive)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ---------- terminal (pty) ----------

// runInPty runs the entry with stdout, stderr and stdin on a pseudo-terminal
// (via the system script(1)) and returns everything shown plus the exit code.
func runInPty(t *testing.T, dir string, env map[string]string, args ...string) ([]byte, int) {
	t.Helper()
	bin := entryBin(t)
	home := t.TempDir()
	full := defaultEnv(t, home)
	for k, v := range env {
		full[k] = v
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin", "freebsd":
		cmd = exec.Command("/usr/bin/script", append([]string{"-q", "/dev/null", bin}, args...)...)
	default:
		quoted := []string{strconv.Quote(bin)}
		for _, a := range args {
			quoted = append(quoted, strconv.Quote(a))
		}
		cmd = exec.Command("script", "-qec", strings.Join(quoted, " "), "/dev/null")
	}
	cmd.Dir = dir
	cmd.Env = envList(full)
	before := snapshotTree(t, dir)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	out := make(chan []byte, 1)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start script(1): %v", err)
	}
	go func() { _ = cmd.Wait(); out <- buf.Bytes() }()
	var shown []byte
	select {
	case shown = <-out:
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		t.Fatalf("entry under a pty did not finish within 4 minutes")
	}
	assertLeftNothing(t, full, home, dir, before)
	return shown, cmd.ProcessState.ExitCode()
}

// firstLine returns the first non-empty line of b.
func firstLine(b []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		s := strings.TrimPrefix(sc.Text(), "^D")
		s = strings.TrimLeftFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ' ' })
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}
