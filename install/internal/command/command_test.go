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
	"github.com/mingosx/mingos/shared/cli"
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
	h := home{env: basedir.Env{Home: dir, LocalAppData: dir, UserProfile: dir}}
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
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"details"`
	exit int
}

// fails runs one command that must fail, started as a program outside the
// home, and returns its error object.
func (h home) fails(t *testing.T, args ...string) failure {
	t.Helper()
	var out, errs bytes.Buffer
	code := command.Run(cli.Output{Stdout: &out, Stderr: &errs}, command.Input{Args: args, Base: h.env, Cwd: h.env.Home})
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
// 「3.6」. Oracle: exit 2, the code usage, --help in its hint.
func TestAWrongCommandLineIsAUsageError(t *testing.T) {
	for _, args := range []string{
		"", "frob", "--frob", "install --frob", "--=x", "install --=x", "uninstall --from d", "install --from",
		"install --from d --from d", "--version=1", "install -- --from d", "uninstall -- --help",
	} {
		t.Run(args, func(t *testing.T) {
			f := newHome(t).fails(t, strings.Fields(args)...)
			if f.exit != 2 || f.Code != "usage" || !strings.Contains(f.Hint, "--help") {
				t.Errorf("exit %d, %+v; want 2 and a usage error", f.exit, f)
			}
			if strings.HasSuffix(args, "--=x") && !strings.HasPrefix(f.Message, "unknown option") {
				t.Errorf("%q; want unknown option", f.Message)
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 [补]「`mingos install` 不给 `--from` 是用法错，退 2，不退 3」; intent 2026-12-26 怎么做「不带
// `--from`…的提示指向安装那一行」. Oracle: exit 2, usage, README's install line
// in the hint.
func TestAnInstallWithoutFromIsAUsageError(t *testing.T) {
	f := newHome(t).fails(t, "install")
	if f.exit != 2 || f.Code != "usage" || !strings.Contains(f.Hint, strings.ReplaceAll(uninstallLine, "uninstall", "install")) {
		t.Errorf("exit %d, %+v; want 2, usage and README's install line in the hint", f.exit, f)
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
		code := command.Run(cli.Output{Stdout: &out}, command.Input{Args: strings.Fields(args)})
		var answer map[string]any
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil || code != 0 || answer[holds] == nil {
			t.Errorf("%s: exit %d, %.200s; want 0 and %s", args, code, out.Bytes(), holds)
		}
	}
	for args, value := range map[string]string{"install --from --help": "--help", "install --from=gone": "gone", "install --from gone --": "gone"} {
		f := newHome(t).fails(t, strings.Fields(args)...)
		if f.Code != "no_source" || f.exit != 3 || filepath.Base(f.Details.Source) != value {
			t.Errorf("%s: exit %d, %s, source %q; want 3, no_source and %s", args, f.exit, f.Code, f.Details.Source, value)
		}
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「命令的位置上别人的文件」:「卸把自己的卸净、报错、不退 0、说出它在哪」; intent
// 2026-12-26 怎么做「卸载的失败一律指向卸载那一行」. Oracle: a script at the root's place:
// exit 3, target_not_ours, details.path that script, README's uninstall line
// in the hint; the script left, the lock not.
func TestAnUninstallThatFindsAnotherProgramInItsPlaceFailsAndSaysWhereItIs(t *testing.T) {
	h := newHome(t)
	h.write(t, h.places.Root.Path, "a script")
	f := h.fails(t, "uninstall")
	if f.exit != 3 || f.Code != "target_not_ours" || f.Details.Path != h.places.Root.Path || !strings.Contains(f.Hint, uninstallLine) {
		t.Errorf("exit %d, %+v; want 3, target_not_ours, %s and README's uninstall line %q", f.exit, f, h.places.Root.Path, uninstallLine)
	}
	if data, err := os.ReadFile(h.places.Root.Path); err != nil || string(data) != "a script" {
		t.Errorf("the script was touched: %q, %v", data, err)
	}
	if _, err := os.Lstat(h.places.Lock); err == nil {
		t.Errorf("the lock file %s is left behind", h.places.Lock)
	}
}

// Intent 2026-12-27 搬进一个文件夹 怎么做「输出里恒空的 `kept` 随之删掉」. Oracle: what an uninstall of
// an empty home prints: its outcome, and no kept.
func TestAnUninstallPrintsNoListOfKeptFiles(t *testing.T) {
	var out bytes.Buffer
	code := command.Run(cli.Output{Stdout: &out}, command.Input{Args: []string{"uninstall"}, Base: newHome(t).env})
	var answer map[string]any
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil || code != 0 || answer["outcome"] != "already_uninstalled" {
		t.Errorf("exit %d, %s; want 0 and already_uninstalled", code, out.Bytes())
	}
	if kept, there := answer["kept"]; there {
		t.Errorf("it prints kept: %v", kept)
	}
}

// Intent 2026-12-27 搬进一个文件夹 怎么做「缺了或不是绝对路径就报错、不猜，根与安装程序叫人去设 `LOCALAPPDATA` 的提示同批改对」. Oracle:
// each variable this system's places are built on in turn unset, the others
// as they are: base_dir_unknown, with that variable named in the hint.
func TestAMissingVariableIsNamedInTheHint(t *testing.T) {
	unset := map[string]func(*basedir.Env){"HOME": func(e *basedir.Env) { e.Home = "" }}
	if runtime.GOOS == "windows" {
		unset = map[string]func(*basedir.Env){
			"USERPROFILE":  func(e *basedir.Env) { e.UserProfile = "" },
			"LOCALAPPDATA": func(e *basedir.Env) { e.LocalAppData = "" },
		}
	}
	for name, take := range unset {
		h := newHome(t)
		take(&h.env)
		if f := h.fails(t, "uninstall"); f.exit != 3 || f.Code != "base_dir_unknown" || !strings.Contains(f.Hint, name) {
			t.Errorf("without %s: exit %d, %+v; want 3, base_dir_unknown and %s in the hint", name, f.exit, f, name)
		}
	}
}
