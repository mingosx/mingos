package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// A command line the root does not understand must start no component.
// Oracle: exit 2, one error object with the code usage and --help in its hint.
func TestAWrongCommandLineIsAUsageError(t *testing.T) {
	for _, args := range []string{"", "--frobnicate", "-z", "--frobnicate word"} {
		t.Run(args, func(t *testing.T) {
			var out, errs bytes.Buffer
			code := Run(cli.Output{Stdout: &out, Stderr: &errs}, Input{Args: strings.Fields(args)})
			var e struct{ Type, Code, Hint string }
			if err := json.Unmarshal(out.Bytes(), &e); err != nil {
				t.Fatalf("%v: %s", err, out.Bytes())
			}
			if code != 2 || e.Type != "error" || e.Code != "usage" || !strings.Contains(e.Hint, "--help") || errs.Len() > 0 {
				t.Errorf("exit %d, stderr %q, %s; want 2, silence and a usage error", code, errs.Bytes(), out.Bytes())
			}
		})
	}
}

// A caller whose disk is full must not take silence for success.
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
