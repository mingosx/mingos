package command_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/mingosx/mingos/components/panel/internal/command"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// An assistant that types the word must be told at once, not left waiting inside
// a full-screen page nobody sees.
func TestThePanelNeedsATerminal(t *testing.T) {
	home := t.TempDir()
	in := command.Input{Args: []string{"panel"}, Context: spacecontract.Context{Cwd: home},
		Base: basedir.Env{Home: home, UserProfile: home, LocalAppData: home}}
	var out, errs bytes.Buffer
	code := command.Run(cli.Output{Stdout: &out, Stderr: &errs}, in)
	var e struct{ Type, Code string }
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || code != cli.ExitUsage || e.Type != "error" || e.Code != "usage" || errs.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q; want 2 and one usage error", code, &out, &errs)
	}
}
