package command_test

// The installer's commands run in this process, below a temporary home, on
// every system: what needs no release and no program of its own.

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/command"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

type home struct{ env basedir.Env }

func newHome(t *testing.T) home {
	dir := t.TempDir()
	return home{basedir.Env{Home: dir, LocalAppData: dir, UserProfile: dir}}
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

// Whoever types `mingos install` to update must be told the line that does; and
// a directory he names is the one he sees from where he is.
func TestAnInstallNeedsAReleaseDirectory(t *testing.T) {
	line := "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh"
	if runtime.GOOS == "windows" {
		line = "irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex"
	}
	h := newHome(t)
	if f := h.fails(t, "install"); f.exit != 2 || f.Code != "usage" || !strings.Contains(f.Hint, line) {
		t.Errorf("exit %d, %+v; want 2, usage and the install line in the hint", f.exit, f)
	}
	for _, args := range []string{"--components=", "--components space --components space"} {
		if f := h.fails(t, strings.Fields("install --from gone "+args)...); f.exit != 2 || f.Code != "usage" {
			t.Errorf("%s: exit %d, %+v; want 2, usage", args, f.exit, f)
		}
	}
	if f := h.fails(t, "install", "--from", "gone"); f.exit != 3 || f.Code != "release_unusable" || f.Details.Source != filepath.Join(h.env.Home, "gone") {
		t.Errorf("exit %d, %+v; want 3, release_unusable and gone below the working directory", f.exit, f)
	}
}

// Somebody whose home cannot be found must still get help.
func TestHelpNeedsNoHome(t *testing.T) {
	var out bytes.Buffer
	if code := command.Run(cli.Output{Stdout: &out}, command.Input{Args: []string{"install", "--help"}}); code != 0 || !strings.Contains(out.String(), `"exit_codes"`) {
		t.Errorf("exit %d, %s; want 0 and the help", code, out.Bytes())
	}
	if runtime.GOOS == "windows" && !strings.Contains(out.String(), "install.ps1 -ErrorAction Stop;") {
		t.Errorf("the line for adding space must stop if the download fails: %s", out.Bytes())
	}
}
