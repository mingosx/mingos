package command_test

// The installer's commands run in this process, below a temporary home, on
// every system: what needs no release and no program of its own.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/command"
	"github.com/mingosx/mingos/components/install/internal/layout"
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

// Typed wrong, removing one component must remove nothing and lead to the help
// that writes the whole command, or somebody who mistypes the words after the
// uninstall line loses all of mingos. Typed right, it ends by saying which
// component went and where its data stays, not that mingos did.
func TestUninstallingAComponentByName(t *testing.T) {
	h := newHome(t)
	places, err := layout.Resolve(h.env)
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(h.env.Home, ".mingos", "space")
	var files, space, optional []string // of the whole install; of space; of every optional component
	for _, p := range places.Programs {
		files = append(files, p.Files()...)
		if p.OptionalName() != "" {
			optional = append(optional, p.Files()...)
		}
		if p.OptionalName() == "space" {
			space = p.Files()
		}
	}
	files = append(files, filepath.Join(data, "spaces.jsonl"))
	install := func() {
		for _, path := range files {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	there := func(said string, removed []string) {
		t.Helper()
		for _, path := range files {
			if _, err := os.Lstat(path); (err == nil) == slices.Contains(removed, path) {
				t.Errorf("%s: %s: %v", said, path, err)
			}
		}
	}
	run := func(terminal bool, args string) string {
		t.Helper()
		var out, errs bytes.Buffer
		in := command.Input{Args: strings.Fields(args), Base: h.env, Cwd: h.env.Home, Self: places.Programs[0].Path} // the installed installer
		if code := command.Run(cli.Output{Stdout: &out, Stderr: &errs, Terminal: terminal}, in); code != 0 {
			t.Errorf("%s exited %d\n%s%s", args, code, out.Bytes(), errs.Bytes())
		}
		return strings.TrimSpace(out.String())
	}
	install()
	for _, args := range []string{"uninstall space", "uninstall --components install", "uninstall --components nope", "uninstall --components space,install"} {
		if f := h.fails(t, strings.Fields(args)...); f.exit != 2 || f.Code != "usage" || !strings.Contains(f.Hint, "mingos uninstall --help") {
			t.Errorf("%s: exit %d, %+v; want 2, usage and the uninstall's help in the hint", args, f.exit, f)
		}
		there(args, nil)
	}
	for _, terminal := range []bool{false, true} {
		if said := run(terminal, "uninstall --help"); !strings.Contains(said, "mingos uninstall --components ") {
			t.Errorf("terminal %v: the help does not write the whole command:\n%s", terminal, said)
		}
	}
	for names, gone := range map[string][]string{"space": space, "all": optional} {
		install()
		var r struct {
			Outcome  string
			KeptDirs []string `json:"kept_dirs"`
		}
		said := run(false, "uninstall --components "+names)
		if err := json.Unmarshal([]byte(said), &r); err != nil || r.Outcome != "uninstalled" || !slices.Equal(r.KeptDirs, []string{data}) {
			t.Errorf("%s: %s (%v); want uninstalled and kept_dirs %s alone", names, said, err, data)
		}
		there(names, gone)
		install()
		said = run(true, "uninstall --components "+names)
		last := said[strings.LastIndex(said, "\n")+1:]
		if !strings.HasPrefix(last, "✓ ") || !strings.Contains(last, "space") || !strings.Contains(last, "uninstalled") || strings.Contains(last, "mingos is") || !strings.Contains(said, data) {
			t.Errorf("%s: a person reads\n%s\nwant space named last as uninstalled, and %s", names, said, data)
		}
		there(names, gone)
	}
}
