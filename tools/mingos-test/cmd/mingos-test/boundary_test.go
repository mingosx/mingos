//go:build unix

package main

// The command's own boundary: arguments, help, version, broken pipe,
// abort, terminal rendering, and starting it through `go tool` in a
// minimal environment.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Intent:「守开发标准第三章」——「`--help` 与 `-h` 先于一切校验、退 0」.
// Oracle: dev standard 3.5 — help is intercepted before any validation or
// side effect; here it comes together with an invalid option value or an
// unknown option, in a directory that is not a Go module at all.
//
//mingos:tier 2
func TestHelpComesBeforeAnyValidationAndExitsZero(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--help"},
		{"-h"},
		{"--seed", "not-a-number", "--help"},
		{"--no-such-option", "-h"},
	} {
		h := readHelp(t, args...)
		names := map[string]bool{}
		for _, o := range h.Options {
			names[o.Name] = true
		}
		for _, want := range []string{"--full", "--seed", "--timeout", "--help", "--version"} {
			if !names[want] {
				t.Errorf("%v: help options %v lack %s", args, h.Options, want)
			}
		}
	}
}

// Intent:「`--version` 退 0、零副作用」; also「机读输出带程序版本」.
// Oracle: dev standard 3.5 (version before every gate, no side effects) —
// run in an empty non-module directory with a fake home: exit 0, one JSON
// object with a version equal to the version a real run reports in its
// first line, and the directory and home stay empty.
//
//mingos:tier 2
func TestVersionHasNoSideEffectsAndMatchesTheRunIdentity(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()
	r := runEntryRaw(t, runSpec{dir: empty, args: []string{"--version"}})
	if r.exitCode != 0 || r.signaled {
		t.Fatalf("--version: exit %d (signaled %v); want 0\n%s%s", r.exitCode, r.signaled, r.stdout, r.stderr)
	}
	var v struct {
		Version string `json:"version"`
	}
	if len(r.stderr) != 0 {
		t.Errorf("--version: machine mode must keep stderr silent; got:\n%s", r.stderr)
	}
	if err := json.Unmarshal(bytes.TrimSpace(r.stdout), &v); err != nil || v.Version == "" {
		t.Fatalf("--version stdout is not one JSON object with a version: %v\n%s", err, r.stdout)
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Errorf("--version wrote into the working directory: %v", entries)
	}
	if entries, _ := os.ReadDir(r.home); len(entries) != 0 {
		t.Errorf("--version wrote into the home directory: %v", entries)
	}

	s := newSample(t, "green", nil)
	run := runEntry(t, runSpec{dir: s.dir})
	if got := run.startVersion(t); got != v.Version {
		t.Errorf("run identity version %q differs from --version %q", got, v.Version)
	}
}

// Intent:「用法错退 2 并只报一行加 help 指针」and「参数拼错时报错里给出全部可用参数」.
// Oracle: dev standard 3.3/3.6; the list of options comes from the help the
// program itself prints (single source), not from this test.
//
//mingos:tier 2
func TestUsageErrorsExitTwoWithOneLineAndAHelpPointer(t *testing.T) {
	t.Parallel()
	h := readHelp(t, "--help")
	for _, args := range [][]string{{"--no-such-option"}, {"--ful"}} {
		s := newSample(t, "green", nil)
		r := runEntry(t, runSpec{dir: s.dir, args: args})
		if r.exitCode != 2 || r.signaled {
			t.Errorf("%v: exit %d (signaled %v); want 2", args, r.exitCode, r.signaled)
		}
		if r.termType != "error" || len(r.lines) != 1 {
			t.Errorf("%v: want exactly one line, an error object; got %d line(s), terminal %q", args, len(r.lines), r.termType)
		}
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(r.terminal, &e)
		if e.Code == "" || strings.ContainsFunc(e.Code, func(c rune) bool { return c > 127 || c == ' ' }) {
			t.Errorf("%v: error code %q; want a stable ASCII identifier", args, e.Code)
		}
		if !strings.Contains(string(r.terminal), "--help") {
			t.Errorf("%v: error does not point to --help: %s", args, r.terminal)
		}
		for _, o := range h.Options {
			if !strings.Contains(string(r.terminal), o.Name) {
				t.Errorf("%v: error does not list available option %s: %s", args, o.Name, r.terminal)
			}
		}
	}
}

// Intent:「`--` 之后的词不当选项」.
// Two halves: a parser that does not know `--` at all must fail the first
// (TestGamma after `--` is a real test name and must run); one that treats
// what follows as options must fail the second.
// Oracle: after `--`, "--help" is not the help option: the run must not
// print help and succeed — whether the entry then reports zero selected
// tests or rejects the name, it ends in a summary or error object, non-zero.
//
//mingos:tier 2
func TestWordsAfterDoubleDashAreTestNamesNotOptions(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	ok := runEntry(t, runSpec{dir: s.dir, args: []string{"--", "TestGamma"}})
	if ok.exitCode != 0 || ok.signaled {
		t.Errorf("-- TestGamma: exit %d (signaled %v); want 0 — `--` ends the options and TestGamma runs\n%s", ok.exitCode, ok.signaled, ok.terminal)
	} else {
		ok.summary(t).mustOutcomeIn(t, s.pkg("twin"), "TestGamma", "pass")
	}
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"--", "--help"}})
	if r.exitCode == 0 || r.signaled {
		t.Errorf("-- --help: exit %d (signaled %v); want a non-zero exit, not help", r.exitCode, r.signaled)
	}
	if strings.Contains(string(r.stdout), `"exit_codes"`) {
		t.Errorf("-- --help printed the help document:\n%s", r.stdout)
	}
}

// Intent:「下游提前关管道时按实际结果退码、不吐栈」.
// Oracle: dev standard 3.1 — a writing long task finishes the unit in
// flight or stops at a safe point, starts nothing new, and exits by its real
// result. Which units had started depends on timing, so the exact code is
// not fixed here; what the failing sample can never honestly give is exit 0,
// a death by SIGPIPE, or a stack dump.
//
//mingos:tier 2
func TestClosingStdoutEarlyKeepsTheRealExitCodeWithoutAStack(t *testing.T) {
	t.Parallel()
	s := newSample(t, "failing", nil)
	home := t.TempDir()
	cmd, env := startEntry(t, runSpec{dir: s.dir}, home)
	before := snapshotTree(t, s.dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	first, _ := bufio.NewReader(out).ReadString('\n')
	_ = out.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		t.Fatalf("entry did not finish after its stdout was closed")
	}
	if first == "" {
		t.Fatalf("no first line before closing the pipe")
	}
	code, signaled, sig := waitStatus(err, cmd)
	if signaled || code == 0 {
		t.Errorf("after the reader went away: exit %d, signaled %v (%v); want a non-zero exit by the run's real result", code, signaled, sig)
	}
	if bytes.Contains(stderr.Bytes(), []byte("goroutine ")) || bytes.Contains(stderr.Bytes(), []byte("panic")) {
		t.Errorf("stack or panic on stderr after the pipe closed:\n%s", stderr.Bytes())
	}
	assertLeftNothing(t, env, home, s.dir, before)
}

// Intent:「时限落在包上」——「样本里卡死的测试包到点被收掉，整个进程组不留孤儿，结局记处理完
// 结论不好、写明是超时」.
// Oracle: the hang sample's TestHangs sleeps for an hour after starting a
// /bin/sleep grandchild and recording both pids; with a 3s limit the
// package must be collected long before that, both pids must be gone, and
// the unrelated package's TestFine still passes.
//
//mingos:tier 3
func TestHangingPackageIsKilledAtItsLimitWithItsWholeProcessGroup(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "pids")
	s := newSample(t, "hang", map[string]string{"h/zz_gen_test.go": genConst("h", "pidFile", pidFile)})
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"--timeout", "3s"}})
	pids := readPids(t, pidFile, time.Second)
	assertAllGone(t, pids)
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1 (one processed-bad, others passed)", r.exitCode, r.signaled)
	}
	if r.elapsed > 90*time.Second {
		t.Errorf("run took %v with a 3s package limit", r.elapsed)
	}
	sum := r.summary(t)
	if o := sum.mustOutcome(t, "TestHangs", "fail"); o.Reason != "timeout" {
		t.Errorf("TestHangs reason = %q; want \"timeout\"", o.Reason)
	}
	sum.mustOutcome(t, "TestFine", "pass")
}

// Intent:「调用方中止」——「收到中止信号后收尾、照被中止的方式结束，不退 0」.
// Oracle: dev standard 3.2 — on POSIX the entry ends itself with the last
// abort signal it got. The hang sample is mid-run (its pid file exists)
// when SIGINT reaches the entry; afterwards the entry must have died of
// SIGINT and the hanging test's process group must be gone.
//
//mingos:tier 2
func TestAbortSignalEndsTheRunAsAbortedAndLeavesNoOrphans(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "pids")
	s := newSample(t, "hang", map[string]string{"h/zz_gen_test.go": genConst("h", "pidFile", pidFile)})
	home := t.TempDir()
	cmd, env := startEntry(t, runSpec{dir: s.dir, args: []string{"TestHangs"}}, home)
	before := snapshotTree(t, s.dir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	pids := readPids(t, pidFile, 60*time.Second)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	var err error
	select {
	case err = <-done:
	case <-time.After(60 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		for _, p := range pids {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
		t.Fatalf("entry still running 60s after SIGINT")
	}
	code, signaled, sig := waitStatus(err, cmd)
	if !signaled || sig != syscall.SIGINT {
		t.Errorf("after SIGINT: exit %d, signaled %v (%v); want the entry to end by SIGINT", code, signaled, sig)
	}
	assertAllGone(t, pids)
	assertLeftNothing(t, env, home, s.dir, before)
}

// Intent:「封死两层」——「测试进程里读到的家目录是沙箱、不是真家目录；白名单之外的环境变量在
// 测试进程里看不到」, and「`-exec` 那层让测试进程一起来就只看得见白名单构造的环境…钉住时区」.
// The intent discarded「只用 `TestMain` 封死」because package-level variables
// and init run before TestMain, so the probe reads HOME and the environment
// at package init: only the -exec layer can have cleaned them by then.
// Oracle: the sealprobe sample — TestEnvSealedFromInit compares those init
// values with the entry's fake home and an extra variable given to the
// entry; TestRecordZone writes the zone the test process uses, and two runs
// started under different host TZ values must see the same zone;
// TestZonePinnedFromInit checks the zone at package init against the one
// shared/testseal names (single source) — so a -exec layer that hands over
// no TZ at all (process falls back to the machine's zone) is caught too,
// unless the machine itself runs in that zone;
// TestSentinelFails always fails, proving outcomes were really observed.
//
//mingos:tier 2
func TestTestProcessesStartWithOnlyTheWhitelistAndAPinnedZone(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	leakValue := "mingos-leak-" + filepath.Base(t.TempDir())
	zoneFile := filepath.Join(t.TempDir(), "zone")
	s := newSample(t, "sealprobe", map[string]string{"p/zz_gen_test.go": genConst("p",
		"fakeHome", home, "leakName", "MINGOS_PROBE_LEAK", "leakValue", leakValue, "zoneFile", zoneFile)})
	var zones []string
	for _, tz := range []string{"Pacific/Chatham", "America/Los_Angeles"} {
		_ = os.Remove(zoneFile)
		cmd, env := startEntry(t, runSpec{dir: s.dir, env: map[string]string{
			"MINGOS_PROBE_LEAK": leakValue, "TZ": tz,
		}}, home)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		before := snapshotTree(t, s.dir)
		err := runBounded(t, cmd)
		r := &result{stdout: stdout.Bytes(), stderr: stderr.Bytes(), home: home}
		r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
		assertLeftNothing(t, env, home, s.dir, before)
		checkMachine(t, r)
		sum := r.summary(t)
		sum.mustOutcome(t, "TestEnvSealedFromInit", "pass")
		sum.mustOutcome(t, "TestRecordZone", "pass")
		sum.mustOutcome(t, "TestZonePinnedFromInit", "pass")
		sum.mustOutcome(t, "TestSentinelFails", "fail")
		data, err := os.ReadFile(zoneFile)
		if err != nil {
			t.Fatalf("TZ=%s: zone file not written: %v", tz, err)
		}
		zones = append(zones, strings.TrimSpace(string(data)))
	}
	if zones[0] != zones[1] {
		t.Errorf("test processes used zone %q under host TZ=Pacific/Chatham and %q under TZ=America/Los_Angeles; want one pinned zone", zones[0], zones[1])
	}
}

// runBounded runs cmd (in its own process group) with a 4-minute ceiling.
func runBounded(t *testing.T, cmd *exec.Cmd) error {
	t.Helper()
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %v: %v", cmd.Args, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("%v did not finish within 4 minutes; killed its process group", cmd.Args)
		return nil
	}
}

// Intent:「封死两层」(the TestMain layer: 绕开入口的直跑由启动处的封死兜住).
// Oracle: the sealdirect sample run with plain `go test`, no entry, HOME set
// to a writable fake home; its TestMain goes through shared/testseal, and
// the test inside checks HOME was rewritten to something uncreatable.
// go test's own -json events are the observation.
//
//mingos:tier 2
func TestDirectGoTestRunIsSealedByTestMain(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	s := newSample(t, "sealdirect", map[string]string{"d/zz_gen_test.go": genConst("d", "fakeHome", home)})
	cmd := exec.Command(goBin(), "test", "-count=1", "-json", "./d")
	cmd.Dir = s.dir
	cmd.Env = []string{
		"PATH=" + childPath(), "HOME=" + home, "GOCACHE=" + shared.cache,
		"GOTOOLCHAIN=local", "GOPROXY=off", "TMPDIR=" + os.TempDir(),
	}
	entryBin(t) // makes sure the shared cache directory exists
	var buf bytes.Buffer
	cmd.Stdout = &buf
	_ = runBounded(t, cmd)
	out := buf.Bytes()
	passed := false
	for _, line := range strings.Split(string(out), "\n") {
		var ev struct{ Action, Test string }
		if json.Unmarshal([]byte(line), &ev) == nil && ev.Test == "TestHomeSealedDirect" && ev.Action == "pass" {
			passed = true
		}
	}
	if !passed {
		t.Errorf("TestHomeSealedDirect did not pass under plain go test; the TestMain seal did not rewrite HOME\n%s", out)
	}
}

// Intent:「有测试包没经封死模块时成员门报错、一条不跑」.
// Oracle: the nogate sample — package ungated has tests but no TestMain;
// package selfmain has a TestMain that calls m.Run without the sealing
// module; package gated is fine and writes a marker if it ever runs. The
// run must fail with a registered code, name both offending packages, and
// leave no marker.
//
//mingos:tier 2
func TestPackageNotGoingThroughTheSealStopsTheWholeRun(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "ran")
	s := newSample(t, "nogate", map[string]string{"gated/zz_gen_test.go": genConst("gated", "marker", marker)})
	r := runEntry(t, runSpec{dir: s.dir})
	assertRegisteredFailure(t, r)
	for _, p := range []string{s.pkg("ungated"), s.pkg("selfmain")} {
		if !strings.Contains(string(r.terminal), p) {
			t.Errorf("terminal line does not name %s:\n%s", p, r.terminal)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("gated.TestWritesMarker ran; the membership gate must stop every test")
	}
}

// Intent:「终端里另行渲染同一个结果」——「标准输出是终端时出给人看的渲染，结论与退出码和机读
// 一致；`NO_COLOR` 下不出颜色码」.
// Oracle: the machine-mode exit codes of the same samples (1 failing, 0
// green); CLI output guide — ✓/✗ mark the outcome, the failing test is named,
// NO_COLOR means no colour escape codes; the screen is not JSON Lines.
//
//mingos:tier 2
func TestTerminalRenderingMatchesTheMachineResultWithoutColourUnderNoColor(t *testing.T) {
	t.Parallel()
	noColor := map[string]string{"NO_COLOR": "1", "TERM": "xterm-256color"}

	failing := newSample(t, "failing", nil)
	shown, code := runInPty(t, failing.dir, noColor)
	if code != 1 {
		t.Errorf("failing sample on a terminal: exit %d; machine mode exits 1\n%s", code, shown)
	}
	if !bytes.Contains(shown, []byte("TestBroken")) || !bytes.Contains(shown, []byte("✗")) {
		t.Errorf("failing sample on a terminal does not show ✗ and the failing TestBroken:\n%s", shown)
	}
	if colourCode(shown) {
		t.Errorf("NO_COLOR set, but the screen carries colour escape codes:\n%q", shown)
	}
	var obj map[string]any
	if json.Unmarshal([]byte(firstLine(shown)), &obj) == nil {
		t.Errorf("on a terminal the first line is still a JSON object: %s", firstLine(shown))
	}

	green := newSample(t, "green", nil)
	shown, code = runInPty(t, green.dir, noColor)
	if code != 0 {
		t.Errorf("green sample on a terminal: exit %d; machine mode exits 0\n%s", code, shown)
	}
	if !bytes.Contains(shown, []byte("✓")) || bytes.Contains(shown, []byte("✗")) {
		t.Errorf("green sample on a terminal: want ✓ and no ✗:\n%s", shown)
	}
}

// colourCode reports whether b holds an SGR sequence that sets a colour
// (30–37, 39, 40–47, 49, 90–97, 100–107, or 38/48 extended).
func colourCode(b []byte) bool {
	s := string(b)
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return false
		}
		s = s[i+2:]
		j := strings.IndexByte(s, 'm')
		if j < 0 {
			return false
		}
		for _, p := range strings.Split(s[:j], ";") {
			switch {
			case len(p) == 2 && (p[0] == '3' || p[0] == '4' || p[0] == '9') && p[1] >= '0' && p[1] <= '9':
				return true
			case len(p) == 3 && p[0] == '1' && p[1] == '0':
				return true
			}
		}
		s = s[j+1:]
	}
}

// Intent:「只给 Go、不给他家目录的任何配置，照样跑得通」——「环境只给 Go 所在目录与调用方给的
// `GOCACHE`、不给家目录时，入口照样跑完并如实报结局」; also「经 `go tool mingos-test` 起」.
// Oracle: a host module that registers this module's mingos-test as a tool
// (replace → this checkout) is run with `go tool mingos-test` under an
// environment of exactly PATH=<go's directory> and GOCACHE; its one test
// passes, so the truthful result is exit 0 with one pass. `--version`
// through the same path exits 0.
//
//mingos:tier 2
func TestGoToolStartsTheEntryWithOnlyGoAndGOCACHE(t *testing.T) {
	t.Parallel()
	s := newSample(t, "toolhost", nil)
	gomod := "module sample.invalid/toolhost\n\ngo 1.27\n\ntool " + moduleImportPath + "/tools/mingos-test/cmd/mingos-test\n\nrequire " +
		moduleImportPath + " v0.0.0\n\nreplace " + moduleImportPath + " => " + `"` + projectRoot(t) + `"` + "\n"
	s.write(t, "go.mod", gomod)
	cache := t.TempDir()
	before := snapshotTree(t, s.dir)
	run := func(args ...string) *result {
		cmd := exec.Command(goBin(), append([]string{"tool", "mingos-test"}, args...)...)
		cmd.Dir = s.dir
		cmd.Env = []string{"PATH=" + goDir(), "GOCACHE=" + cache}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		done := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { done <- cmd.Wait() }()
		var err error
		select {
		case err = <-done:
		case <-time.After(4 * time.Minute):
			_ = cmd.Process.Kill()
			t.Fatalf("go tool mingos-test %v did not finish", args)
		}
		r := &result{stdout: stdout.Bytes(), stderr: stderr.Bytes()}
		r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
		return r
	}

	v := run("--version")
	if v.exitCode != 0 {
		t.Errorf("go tool mingos-test --version: exit %d\n%s%s", v.exitCode, v.stdout, v.stderr)
	}
	r := run()
	if r.exitCode != 0 || r.signaled {
		t.Fatalf("go tool mingos-test in a minimal environment: exit %d (signaled %v); want 0\nstdout:\n%s\nstderr:\n%s", r.exitCode, r.signaled, r.stdout, r.stderr)
	}
	checkMachine(t, r)
	// With no HOME at all, nothing may land in the working tree either.
	assertTreeUnchanged(t, s.dir, before)
	sum := r.summary(t)
	sum.mustOutcome(t, "TestHosted", "pass")
	if sum.Counts.Passed != 1 {
		t.Errorf("counts = %+v; want exactly 1 passed", sum.Counts)
	}
	if sum.GoCache.Path != cache || sum.GoCache.Source != "GOCACHE" {
		t.Errorf("gocache = %+v; want the caller's %s echoed as GOCACHE", sum.GoCache, cache)
	}
}

// streamLines starts the entry on spec and delivers stdout lines on a
// channel (closed at EOF); the caller owns cmd and its stdout pipe.
func streamLines(t *testing.T, spec runSpec, home string) (*exec.Cmd, map[string]string, io.ReadCloser, <-chan string) {
	t.Helper()
	cmd, env := startEntry(t, spec, home)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 256)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return cmd, env, out, lines
}

// Intent:「入口按长任务出 JSON Lines：首行运行身份与程序版本、中间进度、末行唯一的终态
// 汇总」; dev standard 3.1 (a long task's caller reads progress before the run
// ends); CLI output guide「在跑的要显得在跑」. Added after code review r2
// (progress was held back until a whole package ended: 146 s of silence).
// Oracle: the streaming sample's package keeps running — its last-started
// test waits for the outer test — while its other two tests have already
// finished (they recorded themselves). Before the package is released, the
// machine output must already carry a progress line naming one of the
// finished tests. Final outcomes stay the summary's business.
//
//mingos:tier 2
func TestProgressStreamsWhileAPackageIsStillRunning(t *testing.T) {
	t.Parallel()
	records := t.TempDir()
	release := filepath.Join(t.TempDir(), "release")
	s := newSample(t, "streaming", map[string]string{"s/zz_gen_test.go": genConst("s", "recordDir", records, "releaseFile", release)})
	home := t.TempDir()
	before := snapshotTree(t, s.dir)
	cmd, env, _, lines := streamLines(t, runSpec{dir: s.dir}, home)
	defer func() { _ = os.WriteFile(release, nil, 0o644) }()

	// Wait (bounded) until all three have started: two finished, one holding.
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if entries, _ := os.ReadDir(records); len(entries) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the streaming sample's tests did not all start within 2 minutes")
		}
		time.Sleep(50 * time.Millisecond)
	}
	entries, _ := os.ReadDir(records)
	var seen []string
	early := false
	wait := time.After(20 * time.Second)
collect:
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				break collect
			}
			seen = append(seen, l)
			if strings.Contains(l, `"progress"`) {
				for _, e := range entries {
					if strings.Contains(l, e.Name()) {
						early = true
					}
				}
			}
			if early {
				break collect
			}
		case <-wait:
			break collect
		}
	}
	if !early {
		t.Errorf("while the package was still running (held open by its last test), no progress line named any of its finished tests within 20s; lines so far:\n%s", strings.Join(seen, "\n"))
	}
	_ = os.WriteFile(release, nil, 0o644)
	for range lines {
	}
	_ = waitBounded(t, cmd)
	assertLeftNothing(t, env, home, s.dir, before)
}

// waitBounded waits for an already started cmd with a 4-minute ceiling.
func waitBounded(t *testing.T, cmd *exec.Cmd) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("%v did not finish within 4 minutes; killed its process group", cmd.Args)
		return nil
	}
}

// Intent:「故意弄坏一条测试再跑，它报红…退出时不报成功」, dev standard 3.1 (after
// the reader goes away, exit by the real result) and 3.2「失败绝不退 0」.
// Added after code review r2 (a package already judged failed was turned
// back into a pass once the run was stopping; with `| grep -m1` the run
// exited 0). Oracle: in the leakpipe sample, package leak passes its test
// and then fails in TestMain (go test: FAIL); package slow is held open by
// the outer test. The reader stops right after it has seen leak's test
// reported as failed; the run must still end non-zero.
//
//mingos:tier 2
func TestFailureAlreadyReportedSurvivesTheReaderGoingAway(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	s := newSample(t, "leakpipe", map[string]string{"slow/zz_gen_test.go": genConst("slow", "releaseFile", release)})
	home := t.TempDir()
	before := snapshotTree(t, s.dir)
	cmd, env, out, lines := streamLines(t, runSpec{dir: s.dir}, home)
	defer func() { _ = os.WriteFile(release, nil, 0o644) }()

	sawFail := false
	wait := time.After(2 * time.Minute)
read:
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				break read
			}
			if strings.Contains(l, "TestLeakyButPasses") && strings.Contains(l, `"fail"`) {
				sawFail = true
				break read
			}
		case <-wait:
			break read
		}
	}
	_ = out.Close()
	_ = os.WriteFile(release, nil, 0o644)
	go func() {
		for range lines {
		}
	}()
	err := waitBounded(t, cmd)
	if !sawFail {
		t.Fatalf("never saw leak.TestLeakyButPasses reported as failed before the run ended")
	}
	code, signaled, sig := waitStatus(err, cmd)
	if signaled || code == 0 {
		t.Errorf("after the reader went away: exit %d, signaled %v (%v); a package go test judged FAIL must not end in exit 0", code, signaled, sig)
	}
	assertLeftNothing(t, env, home, s.dir, before)
}

// Intent:「退出时不报成功」; dev standard 3.1/3.2 (after the reader goes away,
// exit by the real result; a failure never exits 0). Added after code review
// r3: the same place was reported a second time — a test whose package had
// not ended yet was taken as a final pass once the reader left, so the run
// exited 0. Oracle: in the windingdown sample package w's two tests pass,
// then w winds down (15s at most) and fails (go test: FAIL); package tick's
// test finishes only when the outer test lets it, after the reader left. The
// reader leaves as soon as a test is reported as having run, i.e. while the
// package has not ended; whether the entry then waits the package out or
// stops it, it cannot know the package passed, so it must not exit 0.
//
//mingos:tier 2
func TestReaderLeavingWhileAPackageWindsDownDoesNotExitZero(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	tick := filepath.Join(t.TempDir(), "tick")
	s := newSample(t, "windingdown", map[string]string{
		"w/zz_gen_test.go":    genConst("w", "releaseFile", release),
		"tick/zz_gen_test.go": genConst("tick", "tickFile", tick),
	})
	home := t.TempDir()
	before := snapshotTree(t, s.dir)
	cmd, env, out, lines := streamLines(t, runSpec{dir: s.dir}, home)
	defer func() { _ = os.WriteFile(release, nil, 0o644) }()

	saw := false
	wait := time.After(2 * time.Minute)
read:
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				break read
			}
			if strings.Contains(l, `"progress"`) && (strings.Contains(l, "TestWindsDown") || strings.Contains(l, "TestAlsoWindsDown")) {
				saw = true
				break read
			}
		case <-wait:
			break read
		}
	}
	// Leave now, while the package still winds down (it is not released:
	// it ends by itself after 15s unless the entry stops it first); then let
	// package tick finish, so the entry has something to write after the
	// reader has gone and finds out it is gone.
	_ = out.Close()
	_ = os.WriteFile(tick, nil, 0o644)
	go func() {
		for range lines {
		}
	}()
	err := waitBounded(t, cmd)
	if !saw {
		t.Fatalf("never saw a progress line for the windingdown tests before the run ended")
	}
	code, signaled, sig := waitStatus(err, cmd)
	if signaled || code == 0 {
		t.Errorf("reader left while the package was winding down: exit %d, signaled %v (%v); the package fails, the run must not exit 0", code, signaled, sig)
	}
	assertLeftNothing(t, env, home, s.dir, before)
}

// Intent [新发现]/[裁] 2026-12-14 22:22: in his usual environment (a home,
// no GOCACHE: Go's default cache under the home), `go tool mingos-test`
// reported 30 tests as not built — `could not import go/doc (open : no such
// file or directory)`. Cause (tester's probe, Go 1.27.4): go commands run
// without a home that share one cache break once the code changes to import
// a standard package the cache has not compiled yet; with the home on either
// side they do not. The entry ran its go children without the home on his
// default cache, so the run after a code change broke. Oracle: plain Go —
// the warmcache sample's tests pass under go test. Here, as he works: the
// entry runs once through `go tool` (home given, no GOCACHE), the code then
// changes (a new test file importing standard packages nothing compiled
// yet), and the entry runs again on the same cache: the outcome must be the
// true one (all pass, exit 0), and the home still holds nothing but Go's own
// cache and telemetry.
//
//mingos:tier 2
func TestGoToolAfterACodeChangeOnHisDefaultCacheReportsTheTruth(t *testing.T) {
	t.Parallel()
	s := newSample(t, "warmcache", nil)
	gomod := "module sample.invalid/warmcache\n\ngo 1.27\n\ntool " + moduleImportPath + "/tools/mingos-test/cmd/mingos-test\n\nrequire " +
		moduleImportPath + " v0.0.0\n\nreplace " + moduleImportPath + " => " + `"` + projectRoot(t) + `"` + "\n"
	s.write(t, "go.mod", gomod)
	home := t.TempDir()
	env := map[string]string{
		"PATH":    childPath(),
		"HOME":    home,
		"TMPDIR":  t.TempDir(),
		"GOPROXY": "off",
	}
	entry := func() *result {
		t.Helper()
		cmd := exec.Command(goBin(), "tool", "mingos-test")
		cmd.Dir = s.dir
		cmd.Env = envList(env)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		before := snapshotTree(t, s.dir)
		err := runBounded(t, cmd)
		r := &result{stdout: stdout.Bytes(), stderr: stderr.Bytes(), home: home}
		r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
		assertLeftNothing(t, env, home, s.dir, before)
		return r
	}

	first := entry()
	if first.exitCode != 0 {
		t.Fatalf("first run: exit %d\nstdout:\n%s\nstderr:\n%s", first.exitCode, first.stdout, first.stderr)
	}

	s.write(t, "a/later_test.go", "package a\n\nimport (\n\t\"encoding/xml\"\n\t\"io\"\n\t\"net/rpc\"\n\t\"testing\"\n)\n\n"+
		"// TestLater arrives with the code change.\nfunc TestLater(t *testing.T) {\n\t_ = rpc.DefaultServer\n\tif err := xml.EscapeText(io.Discard, []byte(\"a<b\")); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	r := entry()
	if r.exitCode != 0 || r.signaled {
		t.Errorf("second run after the code change: exit %d (signaled %v); want 0\nstdout:\n%s\nstderr:\n%s", r.exitCode, r.signaled, r.stdout, r.stderr)
	}
	checkMachine(t, r)
	sum := r.summary(t)
	sum.mustOutcome(t, "TestFirst", "pass")
	sum.mustOutcome(t, "TestLater", "pass")
	sum.mustOutcome(t, "TestGreeting", "pass")
}

// Intent:「只给 Go、不给他家目录的任何配置，照样跑得通」and [裁] 2026-12-14 22:29:
// with no home at all the go children would see an empty GOMODCACHE, take
// every directory for the immutable module cache and serve stale listings
// and builds from the caller's GOCACHE once the code changes. Oracle: plain
// Go — the warmcache sample's tests pass. Environment exactly PATH=<go's
// directory> and a caller-given GOCACHE: run once through `go tool`, change
// the code (a new test file importing standard packages nothing compiled
// yet), run again on the same cache: all pass, exit 0, the tree untouched.
//
//mingos:tier 2
func TestMinimalEnvironmentAfterACodeChangeStillFindsEveryTest(t *testing.T) {
	t.Parallel()
	s := newSample(t, "warmcache", nil)
	gomod := "module sample.invalid/warmcache\n\ngo 1.27\n\ntool " + moduleImportPath + "/tools/mingos-test/cmd/mingos-test\n\nrequire " +
		moduleImportPath + " v0.0.0\n\nreplace " + moduleImportPath + " => " + `"` + projectRoot(t) + `"` + "\n"
	s.write(t, "go.mod", gomod)
	cache := t.TempDir()
	entry := func() *result {
		t.Helper()
		cmd := exec.Command(goBin(), "tool", "mingos-test")
		cmd.Dir = s.dir
		cmd.Env = []string{"PATH=" + goDir(), "GOCACHE=" + cache}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		before := snapshotTree(t, s.dir)
		err := runBounded(t, cmd)
		r := &result{stdout: stdout.Bytes(), stderr: stderr.Bytes()}
		r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
		assertTreeUnchanged(t, s.dir, before)
		return r
	}
	if first := entry(); first.exitCode != 0 {
		t.Fatalf("first run: exit %d\nstdout:\n%s\nstderr:\n%s", first.exitCode, first.stdout, first.stderr)
	}
	s.write(t, "a/later_test.go", "package a\n\nimport (\n\t\"encoding/xml\"\n\t\"io\"\n\t\"net/rpc\"\n\t\"testing\"\n)\n\n"+
		"// TestLater arrives with the code change.\nfunc TestLater(t *testing.T) {\n\t_ = rpc.DefaultServer\n\tif err := xml.EscapeText(io.Discard, []byte(\"a<b\")); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	r := entry()
	if r.exitCode != 0 || r.signaled {
		t.Errorf("second run after the code change: exit %d (signaled %v); want 0\nstdout:\n%s\nstderr:\n%s", r.exitCode, r.signaled, r.stdout, r.stderr)
	}
	checkMachine(t, r)
	sum := r.summary(t)
	sum.mustOutcome(t, "TestFirst", "pass")
	sum.mustOutcome(t, "TestLater", "pass")
	sum.mustOutcome(t, "TestGreeting", "pass")
}
