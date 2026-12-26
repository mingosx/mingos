package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Intent 测什么「裸 `mingos` 与不认识的选项是用法错」; intent 2026-12-26 干净的开局 怎么做「`--=x` 两边都答不认识的选
// 项」「用法错只留一句加 `--help`」. Oracle: exit 2, one error object with the
// code usage, the message begun as written here, --help in its hint.
func TestAWrongCommandLineIsAUsageError(t *testing.T) {
	for _, r := range []struct{ args, says string }{
		{"", "no word given"},
		{"--frobnicate", "unknown option"},
		{"-z", "unknown option"},
		{"--=x", "unknown option"},
		{"--version=1", "option --version is a switch"},
		{"--frobnicate word", "unknown option"},
	} {
		t.Run(r.args, func(t *testing.T) {
			var out, errs bytes.Buffer
			code := Run(Input{Args: strings.Fields(r.args), Stdout: &out, Stderr: &errs})
			var e struct{ Type, Code, Message, Hint string }
			if err := json.Unmarshal(out.Bytes(), &e); err != nil {
				t.Fatalf("%v: %s", err, out.Bytes())
			}
			if code != 2 || e.Type != "error" || e.Code != "usage" || !strings.HasPrefix(e.Message, r.says) || !strings.Contains(e.Hint, "--help") || errs.Len() > 0 {
				t.Errorf("exit %d, stderr %q, %s; want 2, silence and a usage error saying %s", code, errs.Bytes(), out.Bytes(), r.says)
			}
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「根的错误写不出去时」:「stderr 有一句、退 3」. Oracle: a stdout that takes
// nothing, for an error and for a result.
func TestWhatStdoutDoesNotTakeIsToldOnStderr(t *testing.T) {
	for _, arg := range []string{"--frobnicate", "--version"} {
		t.Run(arg, func(t *testing.T) {
			var errs bytes.Buffer
			code := Run(Input{Args: []string{arg}, Stdout: full{}, Stderr: &errs})
			if said := errs.String(); code != 3 || !strings.HasPrefix(said, "mingos: ") || strings.Index(said, "\n") != len(said)-1 {
				t.Errorf("exit %d, stderr %q; want 3 and one line", code, said)
			}
		})
	}
}

// full is a stdout on a disk with no room left.
type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// Intent 测什么「转圈的，到第 8 层拦下」, [裁] 2026-12-15 01:30 ④: before forwarding the root adds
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
