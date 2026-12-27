package install

// The entry an install adds to the user's Path in the registry and an uninstall
// takes out again, below a key made for each test, read and written by Windows'
// own reg.exe. The real one is looked at by one test in cmd/mingos-install.

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

var keys atomic.Int64

// reg's own failures show in what is read back.
func reg(args ...string) string {
	out, _ := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe"), args...).CombinedOutput()
	return string(out)
}

// startUp gives c a key of its own for the user's Path, with none in it.
func startUp(t *testing.T, _ string, c Config) Config {
	t.Helper()
	c.PathKey = fmt.Sprintf(`Software\mingos-test-%d-%d`, os.Getpid(), keys.Add(1))
	reg("add", `HKCU\`+c.PathKey, "/f")
	t.Cleanup(func() { reg("delete", `HKCU\`+c.PathKey, "/f") })
	return c
}

// userPath is the type of the user's Path and its text as stored, nothing
// expanded; "" when there is none.
func (c Config) userPath() (kind, value string) {
	out := reg("query", `HKCU\`+c.PathKey, "/v", "Path")
	if m := regexp.MustCompile(`(?m)^ +Path +(REG_\w+) {4}(.*?)\r?$`).FindStringSubmatch(out); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// onPath is how many times the command's directory is on the user's Path.
func (c Config) onPath(*testing.T) int {
	_, value := c.userPath()
	return strings.Count(";"+value+";", ";"+filepath.Dir(c.command())+";")
}

// The user's Path is what makes his other programs run: every other entry, and
// the type it is stored as, must survive.
func TestTheUsersPathGetsOneEntryAndKeepsTheRest(t *testing.T) {
	for name, r := range map[string]struct{ kind, value, rest string }{
		"none":                   {"", "", ""},
		"plain":                  {"REG_SZ", `C:\a;C:\b c`, `C:\a;C:\b c;`},
		"with a variable":        {"REG_EXPAND_SZ", `%USERPROFILE%\a;C:\b`, `%USERPROFILE%\a;C:\b;`},
		"a semicolon at its end": {"REG_EXPAND_SZ", `C:\a;`, `C:\a;`},
	} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			set := func(kind, value string) { reg("add", `HKCU\`+c.PathKey, "/v", "Path", "/t", kind, "/d", value, "/f") }
			if r.kind != "" {
				set(r.kind, r.value)
			}
			for range 2 {
				if _, err := Install(c.of("A"), releaseOf("A")); err != nil {
					t.Fatal(err)
				}
				if kind, value := c.userPath(); value != r.rest+filepath.Dir(c.command()) || r.kind != "" && kind != r.kind {
					t.Errorf("installed, Path is %s %q; want %s, %q and the command's directory", kind, value, r.kind, r.rest)
				}
			}
			was, value := c.userPath()
			set(cmp.Or(was, "REG_SZ"), value+`;C:\later`)
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			if kind, value := c.userPath(); value != r.rest+`C:\later` || kind != was {
				t.Errorf("uninstalled, Path is %s %q; want %s %q", kind, value, was, r.rest+`C:\later`)
			}
		})
	}
}
