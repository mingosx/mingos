package install

// The entry an install adds to the user's Path in the registry and an
// uninstall takes out again (intent 2026-12-27 贴一行就真装上 怎么做「Windows」), below a key made for
// each test: the real one is looked at by one test in cmd/mingos-install.
// Windows' own reg.exe writes and reads it.

import (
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

func reg(args ...string) (string, error) {
	out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe"), args...).CombinedOutput()
	return string(out), err
}

// startUp gives c a key of its own for the user's Path, with none in it.
func startUp(t *testing.T, _ string, c Config) Config {
	t.Helper()
	c.PathKey = fmt.Sprintf(`Software\mingos-test-%d-%d`, os.Getpid(), keys.Add(1))
	if out, err := reg("add", `HKCU\`+c.PathKey, "/f"); err != nil {
		t.Fatalf("reg add: %v\n%s", err, out)
	}
	t.Cleanup(func() { _, _ = reg("delete", `HKCU\`+c.PathKey, "/f") })
	return c
}

// userPath is the type of the user's Path and its text as stored, nothing
// expanded; "" when there is none.
func (c Config) userPath() (kind, value string) {
	out, _ := reg("query", `HKCU\`+c.PathKey, "/v", "Path")
	if m := regexp.MustCompile(`(?m)^ +Path +(REG_\w+) {4}(.*?)\r?$`).FindStringSubmatch(out); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// onPath is how many times the command's directory is on the user's Path.
func (c Config) onPath(*testing.T) (n int) {
	_, value := c.userPath()
	for _, entry := range strings.Split(value, ";") {
		if strings.EqualFold(entry, filepath.Dir(c.Places.Root.Path)) {
			n++
		}
	}
	return n
}

// Intent 2026-12-27 贴一行就真装上 测什么「按原类型写回」: 「Path 没有、普通、带 `%变量%`、末尾分号 → 只多一项，其余原文与
// 类型不变；卸后没有我们那项」. Oracle: by hand per row, the type and the text after two installs —
// the entry last, once — and after an uninstall, where a semicolon at the end
// more or less is no difference. A Path that was not there may be of either
// type.
func TestTheUsersPathGetsOneEntryAndKeepsTheRest(t *testing.T) {
	for name, r := range map[string]struct{ kind, value, rest string }{
		"none":                   {"", "", ""},
		"plain":                  {"REG_SZ", `C:\a;C:\b c`, `C:\a;C:\b c;`},
		"with a variable":        {"REG_EXPAND_SZ", `%USERPROFILE%\a;C:\b`, `%USERPROFILE%\a;C:\b;`},
		"a semicolon at its end": {"REG_EXPAND_SZ", `C:\a;`, `C:\a;`},
	} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			if r.kind != "" {
				if out, err := reg("add", `HKCU\`+c.PathKey, "/v", "Path", "/t", r.kind, "/d", r.value, "/f"); err != nil {
					t.Fatalf("reg add: %v\n%s", err, out)
				}
			}
			for range 2 {
				if _, err := Install(c.of("A"), releaseOf("A")); err != nil {
					t.Fatal(err)
				}
				if kind, value := c.userPath(); value != r.rest+filepath.Dir(c.Places.Root.Path) || r.kind != "" && kind != r.kind {
					t.Errorf("installed, Path is %s %q; want %s, %q and the command's directory", kind, value, r.kind, r.rest)
				}
			}
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			if kind, value := c.userPath(); strings.TrimSuffix(value, ";") != strings.TrimSuffix(r.value, ";") || r.kind != "" && kind != r.kind {
				t.Errorf("uninstalled, Path is %s %q; want %s %q", kind, value, r.kind, r.value)
			}
		})
	}
}
