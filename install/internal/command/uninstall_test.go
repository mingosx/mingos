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

	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/install/internal/layout"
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
	Message string `json:"message"`
	Hint    string `json:"hint"`
	Details struct {
		Path string `json:"path"`
	} `json:"details"`
	exit int
}

// fails runs one command that must fail, started as a program outside the
// home, and returns its error object.
func (h home) fails(t *testing.T, args ...string) failure {
	t.Helper()
	var out, errs bytes.Buffer
	code := command.Run(command.Input{
		Args: args, Base: h.env, Cwd: h.env.Home, Stdout: &out, Stderr: &errs,
	})
	var f failure
	if err := json.Unmarshal(out.Bytes(), &f); err != nil {
		t.Fatalf("%q: %v\n%s%s", args, err, out.Bytes(), errs.Bytes())
	}
	if code == 0 || f.Type != "error" {
		t.Fatalf("%q exited %d; want a failure\n%s", args, code, out.Bytes())
	}
	f.exit = code
	return f
}

// Intent 2026-12-26 干净的开局 怎么做「`--=x` 两边都答不认识的选项」「用法错只留一句加 `--help`」; 开发标准
// 「3.6」. Oracle: exit 2, the code usage, the message begun as written here,
// --help in its hint.
func TestAWrongCommandLineIsAUsageError(t *testing.T) {
	for _, r := range []struct{ args, says string }{
		{"", "no word given"},
		{"frob", "unknown word"},
		{"--frob", "unknown option"},
		{"install --frob", "unknown option"},
		{"--=x", "unknown option"},
		{"install --=x", "unknown option"},
		{"uninstall --from d", "option --from belongs to install"},
		{"install --from", "option --from needs a value"},
		{"install --from d --from d", "option --from is given twice"},
		{"--version=1", "option --version is a switch"},
		{"install -- --from d", "install takes no argument"},
		{"uninstall -- --help", "uninstall takes no argument"},
	} {
		t.Run(r.args, func(t *testing.T) {
			f := newHome(t).fails(t, strings.Fields(r.args)...)
			if f.exit != 2 || f.Code != "usage" || !strings.HasPrefix(f.Message, r.says) || !strings.Contains(f.Hint, "--help") {
				t.Errorf("exit %d, %+v; want 2 and a usage error saying %s", f.exit, f, r.says)
			}
		})
	}
}

// 开发标准「3.5」「3.6」. Oracle: --help and --version, where the command takes them,
// are answered with 0 before anything is looked at, a home not even named;
// where --from takes its value they are that value, and = and a last -- change
// nothing: a directory that is not there.
func TestHelpAndVersionComeFirstButNotAsAValue(t *testing.T) {
	for args, holds := range map[string]string{
		"--help": "exit_codes", "-h": "exit_codes", "install --help": "exit_codes", "uninstall -h": "exit_codes",
		"install --from d --help": "exit_codes", "--bogus --help": "exit_codes", "--version": "commit", "install --version": "commit",
	} {
		var out bytes.Buffer
		code := command.Run(command.Input{Args: strings.Fields(args), Stdout: &out})
		var answer map[string]any
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil || code != 0 || answer[holds] == nil {
			t.Errorf("%s: exit %d, %.200s; want 0 and %s", args, code, out.Bytes(), holds)
		}
	}
	for _, args := range []string{"install --from --help", "install --from=gone", "install --from gone --"} {
		if f := newHome(t).fails(t, strings.Fields(args)...); f.Code != "no_source" || f.exit != 3 {
			t.Errorf("%s: exit %d, %s; want 3 and no_source", args, f.exit, f.Code)
		}
	}
}

// Intent 2026-12-26 测什么「没有记录、根还在 → 报失败，说出程序在哪」, 他要什么「程序还在盘上，卸载就不许报「早就卸了」」.
// Oracle: no record, and one of the two programs in its place — the root,
// or the installer alone, as when the root was deleted by hand:
// record_missing, details.path that program, which is left; the lock is
// not (怎么做「卸载删锁文件挂在拿到锁之后的每一条返回路上」).
func TestAnUninstallThatFindsAProgramAndNoRecordFailsAndSaysWhereItIs(t *testing.T) {
	for name, at := range map[string]func(layout.Places) string{
		"the root":      func(p layout.Places) string { return p.Root.Path },
		"the installer": func(p layout.Places) string { return p.Installer.Path },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			program := at(h.places)
			h.write(t, program, "a program")
			f := h.fails(t, "uninstall")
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
			f := h.fails(t, "uninstall")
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
