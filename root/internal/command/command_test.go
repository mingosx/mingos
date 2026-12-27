package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Intent 测什么「裸 `mingos` 与不认识的选项是用法错」; intent 2026-12-26 干净的开局 怎么做「`--=x` 两边都答不认识的选
// 项」「用法错只留一句加 `--help`」. Oracle: exit 2, one error object with the
// code usage and --help in its hint.
func TestAWrongCommandLineIsAUsageError(t *testing.T) {
	for _, args := range []string{"", "--frobnicate", "-z", "--=x", "--version=1", "--frobnicate word"} {
		t.Run(args, func(t *testing.T) {
			var out, errs bytes.Buffer
			code := Run(cli.Output{Stdout: &out, Stderr: &errs}, Input{Args: strings.Fields(args)})
			var e struct{ Type, Code, Message, Hint string }
			if err := json.Unmarshal(out.Bytes(), &e); err != nil {
				t.Fatalf("%v: %s", err, out.Bytes())
			}
			if code != 2 || e.Type != "error" || e.Code != "usage" || !strings.Contains(e.Hint, "--help") || errs.Len() > 0 {
				t.Errorf("exit %d, stderr %q, %s; want 2, silence and a usage error", code, errs.Bytes(), out.Bytes())
			}
			if args == "--=x" && !strings.HasPrefix(e.Message, "unknown option") {
				t.Errorf("%q; want unknown option", e.Message)
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 怎么做「根与安装程序叫人去设 `LOCALAPPDATA` 的提示同批改对」. Oracle: a word
// typed where the variable the components directory is built on is not set,
// every other one is: components_dir_unreadable, with that variable named in
// the hint.
func TestWithoutAHomeTheHintNamesTheVariable(t *testing.T) {
	here := t.TempDir()
	name, base := "HOME", basedir.Env{UserProfile: here, LocalAppData: here}
	if runtime.GOOS == "windows" {
		name, base = "USERPROFILE", basedir.Env{Home: here, LocalAppData: here}
	}
	var out bytes.Buffer
	code := Run(cli.Output{Stdout: &out}, Input{Args: []string{"word"}, Base: base})
	var e struct{ Code, Hint string }
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || code != 3 || e.Code != "components_dir_unreadable" || !strings.Contains(e.Hint, name) {
		t.Errorf("exit %d, %s; want 3, components_dir_unreadable and %s in the hint", code, out.Bytes(), name)
	}
}

// Intent 2026-12-26 干净的开局 测什么「根的错误写不出去时」:「stderr 有一句、退 3」. Oracle: a stdout that takes
// nothing, for an error and for a result.
func TestWhatStdoutDoesNotTakeIsToldOnStderr(t *testing.T) {
	for _, arg := range []string{"--frobnicate", "--version"} {
		t.Run(arg, func(t *testing.T) {
			var errs bytes.Buffer
			code := Run(cli.Output{Identity: cli.NewIdentity("mingos", nil), Stdout: full{}, Stderr: &errs}, Input{Args: []string{arg}})
			if said := errs.String(); code != 3 || !strings.HasPrefix(said, "mingos: ") || strings.Index(said, "\n") != len(said)-1 {
				t.Errorf("exit %d, stderr %q; want 3 and one line", code, said)
			}
		})
	}
}

// full is a stdout on a disk with no room left.
type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// Intent 测什么「转圈的，到第 8 层拦下」: before forwarding the root adds
// one to the depth and refuses when that reaches 8. Oracle: the environment
// handed on, whole: any stale copy of the root's two variables is gone, every
// other variable is there.
func TestAComponentIsHandedTheNextDepthUpToSeven(t *testing.T) {
	const depth, version = contract.EnvDepth + "=", contract.EnvVersion + "=" + contract.Version
	for _, r := range []struct {
		name      string
		env, want []string
	}{
		{"started by a shell", []string{"A=1"}, []string{"A=1", version, depth + "1"}},
		{"at depth 6", []string{"A=1", version, depth + "6"}, []string{"A=1", version, depth + "7"}},
		{"with stale copies", []string{contract.EnvVersion + "=0", "A=1", depth + "2", contract.EnvVersion + "=old", depth + "5"},
			[]string{"A=1", version, depth + "3"}},
		{"at depth 7", []string{depth + "7"}, nil},
		{"at depth 8", []string{depth + "8"}, nil},
	} {
		t.Run(r.name, func(t *testing.T) {
			got, err := componentEnv(r.env)
			slices.Sort(got)
			slices.Sort(r.want)
			if (err != nil) != (r.want == nil) || !slices.Equal(got, r.want) {
				t.Errorf("%q, %v; want %q", got, err, r.want)
			}
		})
	}
}
