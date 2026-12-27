package install

// The entry an install adds to the user's Path in the registry and an
// uninstall takes out again (intent 2026-12-27 贴一行就真装上 怎么做「Windows」), below a key made for
// each test: the real one is read by one test in cmd/mingos-install.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"
)

var (
	advapi32  = syscall.NewLazyDLL("advapi32.dll")
	regSet    = advapi32.NewProc("RegSetKeyValueW") // makes the key when it is not there
	regDelete = advapi32.NewProc("RegDeleteTreeW")
	keys      atomic.Int64
)

// startUp gives c a key of its own for the user's Path, with another value
// in it and no Path.
func startUp(t *testing.T, _ string, c Config) Config {
	t.Helper()
	c.PathKey = fmt.Sprintf(`Software\mingos-test-%d-%d`, os.Getpid(), keys.Add(1))
	t.Cleanup(func() {
		_, _, _ = regDelete.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(c.PathKey))))
	})
	c.setValue(t, "TEMP", syscall.REG_EXPAND_SZ, "x")
	return c
}

func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func (c Config) setValue(t *testing.T, name string, kind uint32, value string) {
	t.Helper()
	data := syscall.StringToUTF16(value)
	if code, _, _ := regSet.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(c.PathKey))), uintptr(unsafe.Pointer(utf16(name))),
		uintptr(kind), uintptr(unsafe.Pointer(&data[0])), uintptr(2*len(data))); code != 0 {
		t.Fatalf("writing %s below %s: %v", name, c.PathKey, syscall.Errno(code))
	}
}

// userPath is the user's Path as it is stored, nothing expanded, and its
// type; type 0 when there is none.
func (c Config) userPath(t *testing.T) (value string, kind uint32) {
	t.Helper()
	if c.PathKey == "" {
		return "", 0
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, utf16(c.PathKey), 0, syscall.KEY_READ, &key); err != nil {
		t.Fatal(err)
	}
	defer syscall.RegCloseKey(key)
	data := make([]uint16, 4096)
	size := uint32(2 * len(data))
	switch err := syscall.RegQueryValueEx(key, utf16("Path"), nil, &kind, (*byte)(unsafe.Pointer(&data[0])), &size); err {
	case nil:
		return syscall.UTF16ToString(data[:size/2]), kind
	case syscall.ERROR_FILE_NOT_FOUND:
		return "", 0
	default:
		t.Fatal(err)
		return "", 0
	}
}

// onPath is how many times the command's directory is on the user's Path.
func (c Config) onPath(t *testing.T) (n int) {
	t.Helper()
	value, _ := c.userPath(t)
	for _, entry := range strings.Split(value, ";") {
		if strings.EqualFold(entry, filepath.Dir(c.Places.Root.Path)) {
			n++
		}
	}
	return n
}

// Intent 2026-12-27 贴一行就真装上 测什么「按原类型写回」: 「Path 没有、普通、带 `%变量%`、末尾分号 → 只多一项，其余原文与
// 类型不变；卸后没有我们那项」; 怎么做「类型不认识就不碰、说一句」. Oracle: by hand per row, the value
// and its type after two installs — the entry last, once — and after an
// uninstall, where a semicolon at the end more or less is no difference. A
// type that is no text stays as it is, and the hint says the directory.
func TestTheUsersPathGetsOneEntryAndKeepsTheRest(t *testing.T) {
	for name, r := range map[string]struct {
		kind      uint32
		value     string
		installed string // before the entry
	}{
		"none":                   {0, "", ""},
		"plain":                  {syscall.REG_SZ, `C:\a;C:\b c`, `C:\a;C:\b c;`},
		"with a variable":        {syscall.REG_EXPAND_SZ, `%USERPROFILE%\a;C:\b`, `%USERPROFILE%\a;C:\b;`},
		"a semicolon at the end": {syscall.REG_EXPAND_SZ, `C:\a;`, `C:\a;`},
		"no text":                {syscall.REG_BINARY, `C:\a`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			if r.kind != 0 {
				c.setValue(t, "Path", r.kind, r.value)
			}
			dir := filepath.Dir(c.Places.Root.Path)
			for range 2 {
				got, err := Install(c.of("A"), releaseOf("A"))
				if err != nil {
					t.Fatal(err)
				}
				value, kind := c.userPath(t)
				if r.kind == syscall.REG_BINARY {
					if value != r.value || kind != r.kind || !strings.Contains(got.PathHint, dir) {
						t.Errorf("Path is %q of type %d, path_hint %q; want it untouched and the hint to name %s", value, kind, got.PathHint, dir)
					}
				} else if value != r.installed+dir || r.kind != 0 && kind != r.kind {
					t.Errorf("Path is %q of type %d; want %q of type %d", value, kind, r.installed+dir, r.kind)
				}
			}
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			if value, kind := c.userPath(t); strings.TrimSuffix(value, ";") != strings.TrimSuffix(r.value, ";") || r.kind != 0 && kind != r.kind {
				t.Errorf("after the uninstall Path is %q of type %d; want %q of type %d", value, kind, r.value, r.kind)
			}
		})
	}
}
