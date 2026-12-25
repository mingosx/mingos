package command_test

// The installer's commands run in this process, below a temporary home, on
// every system: what needs no release and no program of its own.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/install/internal/install"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// uninstallLine is README's line for this system, written out.
var uninstallLine = map[bool]string{
	false: "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh",
	true:  "irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex",
}[runtime.GOOS == "windows"]

type home struct {
	env    basedir.Env
	places layout.Places
}

func newHome(t *testing.T) home {
	t.Helper()
	dir := t.TempDir()
	h := home{env: basedir.Env{Home: dir, LocalAppData: dir}}
	var err error
	if h.places, err = layout.Resolve(h.env); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h home) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

type failure struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Hint    string `json:"hint"`
	Details struct {
		Path string `json:"path"`
	} `json:"details"`
}

// fails runs one command that must fail, started as a program outside the
// home, and returns its error object.
func (h home) fails(t *testing.T, clock install.Clock, args ...string) failure {
	t.Helper()
	var out, errs bytes.Buffer
	code := command.Run(command.Input{
		Args: args, Base: h.env, Cwd: h.env.Home, Self: filepath.Join(t.TempDir(), "mingos-install"),
		Module: "github.com/mingosx/mingos", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Clock: clock, Stdout: &out, Stderr: &errs,
	})
	var f failure
	if err := json.Unmarshal(out.Bytes(), &f); err != nil {
		t.Fatalf("%q: %v\n%s%s", args, err, out.Bytes(), errs.Bytes())
	}
	if code == 0 || f.Type != "error" {
		t.Fatalf("%q exited %d; want a failure\n%s", args, code, out.Bytes())
	}
	return f
}

var realClock = install.Clock{Now: time.Now, Sleep: time.Sleep, After: time.After}

// Intent 2026-12-26 测什么「锁一直被占 → 到时限报忙」(「换成假钟」); 怎么做「卸载的失败一律指向卸载那一行」.
// Takes the place of the two tests that sat out the minute. Oracle: the
// lock held by this test throughout, on a clock that moves only when the
// installer sleeps: busy, once install.LockWait has gone by on it and not
// a second later; the lock still held, its file still at its path; the
// uninstall's hint holds README's uninstall line.
func TestALockHeldThroughoutEndsBusyAtTheBound(t *testing.T) {
	for _, args := range [][]string{{"install", "--from", "release"}, {"uninstall"}} {
		t.Run(args[0], func(t *testing.T) {
			h := newHome(t)
			held, err := lock.Acquire(h.places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep})
			if err != nil {
				t.Fatal(err)
			}
			defer held.Release()
			var waited time.Duration
			f := h.fails(t, install.Clock{
				Now: func() time.Time { return time.Unix(0, 0).Add(waited) },
				Sleep: func(d time.Duration) {
					if waited += d; waited > 10*install.LockWait {
						t.Fatalf("still waiting after %s", waited)
					}
				},
				After: time.After,
			}, args...)
			if f.Code != "busy" {
				t.Errorf("code %q; want busy", f.Code)
			}
			if waited < install.LockWait || waited > install.LockWait+time.Second {
				t.Errorf("gave up after %s; want %s", waited, install.LockWait)
			}
			if _, err := lock.Acquire(h.places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep}); err != lock.ErrBusy {
				t.Errorf("after busy a third asking for the lock got %v; want it still held where it was", err)
			}
			if args[0] == "uninstall" && !strings.Contains(f.Hint, uninstallLine) {
				t.Errorf("hint %q; want it to hold README's uninstall line %q", f.Hint, uninstallLine)
			}
		})
	}
}

// Intent 2026-12-26 测什么「没有记录、根还在 → 报失败，说出程序在哪」, 他要什么「程序还在盘上，卸载就不许报「早就卸了」」.
// Oracle: no record, and one of the two programs in its place — the root,
// or the installer alone, as when the root was deleted by hand:
// record_missing, details.path that program, which is left; the lock is
// not (怎么做「卸载删锁文件挂在拿到锁之后的每一条返回路上」).
func TestAnUninstallThatFindsAProgramAndNoRecordFailsAndSaysWhereItIs(t *testing.T) {
	for name, at := range map[string]func(layout.Places) string{
		"the root":      func(p layout.Places) string { return p.Root },
		"the installer": func(p layout.Places) string { return p.Installer },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			program := at(h.places)
			h.write(t, program, "a program")
			f := h.fails(t, realClock, "uninstall")
			if f.Code != "record_missing" || f.Details.Path != program {
				t.Errorf("code %q, details.path %q; want record_missing and %q", f.Code, f.Details.Path, program)
			}
			if data, err := os.ReadFile(program); err != nil || string(data) != "a program" {
				t.Errorf("the program was touched: %q, %v", data, err)
			}
			h.noLock(t)
		})
	}
}

// Intent 2026-12-26 怎么做「卸载的失败一律指向卸载那一行」「卸载删锁文件挂在拿到锁之后的每一条返回路上」. Oracle:
// a record that cannot be used, two ways, by hand: its code, README's
// uninstall line in the hint, the record left, the lock not.
func TestAnUninstallThatCannotUseTheRecordHintsTheUninstallLine(t *testing.T) {
	for code, record := range map[string]string{
		"record_unreadable": "not json",
		"record_too_new":    `{"min_reader_version":99,"min_writer_version":99}`,
	} {
		t.Run(code, func(t *testing.T) {
			h := newHome(t)
			h.write(t, h.places.Receipt, record)
			f := h.fails(t, realClock, "uninstall")
			if f.Code != code || !strings.Contains(f.Hint, uninstallLine) {
				t.Errorf("code %q, hint %q; want %s and README's uninstall line %q", f.Code, f.Hint, code, uninstallLine)
			}
			if data, err := os.ReadFile(h.places.Receipt); err != nil || string(data) != record {
				t.Errorf("the record was touched: %q, %v", data, err)
			}
			h.noLock(t)
		})
	}
}

func (h home) noLock(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(h.places.Lock); err == nil {
		t.Errorf("the lock file %s is left behind", h.places.Lock)
	}
}
