//go:build windows

package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"
)

var (
	regSetValueEx      = syscall.NewLazyDLL("advapi32.dll").NewProc("RegSetValueExW")
	sendMessageTimeout = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")
)

// addToPath has new windows find the command by name. Its directory is
// mingos's own, so an entry for it in the user's Path is all there is to look
// for. It returns what to tell the user, "" when there is nothing to do.
func addToPath(c Config) string {
	dir := filepath.Dir(c.Places.Command().Path)
	added, err := editPath(c.PathKey, func(path string) string {
		switch {
		case withoutEntry(path, dir) != path:
			return path
		case path == "" || strings.HasSuffix(path, ";"):
			return path + dir
		}
		return path + ";" + dir
	})
	onPath, _ := lookPath(c.PathList, c.Places.Command().Path)
	switch {
	case added:
		return "Added " + dir + " to your user Path" + openWindow
	case onPath:
		return ""
	case err != nil:
		return "warning: mingos is not on your PATH, and your user Path could not be changed: " + err.Error() +
			"\nhint: add this directory to it, then open a new terminal window\n      " + dir
	}
	return "Your user Path already has " + dir + openWindow
}

// clearPathLeftovers: the registry takes a value whole, without a file beside.
func clearPathLeftovers(Config) []func() error { return nil }

// takeOffPath is the step that takes the command's directory out of the
// user's Path. No uninstall fails by it: tell says that it stays, and why.
func takeOffPath(c Config, tell func(string)) []func() error {
	dir := filepath.Dir(c.Places.Command().Path)
	return []func() error{func() error {
		if _, err := editPath(c.PathKey, func(path string) string { return withoutEntry(path, dir) }); err != nil {
			tell("warning: your user Path could not be changed: " + err.Error() +
				"\nhint: take this directory out of it, if it is there\n      " + dir)
		}
		return nil
	}}
}

func withoutEntry(path, dir string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(path, ";"), func(entry string) bool { return strings.EqualFold(entry, dir) }), ";")
}

// editPath replaces the user's Path, in the registry below key, by what edit
// makes of it: the text as it is stored, %variables% and all, which goes back
// as the type it had. Then it tells the open windows, changed or not: a run
// stopped before it did leaves that to the next.
func editPath(key string, edit func(path string) string) (changed bool, err error) {
	defer tellWindows()
	keyName, _ := syscall.UTF16PtrFromString(key)
	name, _ := syscall.UTF16PtrFromString("Path")
	var k syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyName, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE, &k); err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(k)
	buf := make([]uint16, 1<<15) // the longest a variable can be; a longer one is an error
	kind, size := uint32(syscall.REG_EXPAND_SZ), uint32(2*len(buf))
	err = syscall.RegQueryValueEx(k, name, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size)
	switch {
	case errors.Is(err, syscall.ERROR_FILE_NOT_FOUND): // none yet: an empty one, of the type Windows gives it
		buf, kind = buf[:0], syscall.REG_EXPAND_SZ
	case err != nil:
		return false, err
	case kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ:
		return false, fmt.Errorf("it is no text but of the registry type %d", kind)
	}
	path := syscall.UTF16ToString(buf)
	text, err := syscall.UTF16FromString(edit(path))
	if err != nil || syscall.UTF16ToString(text) == path {
		return false, err
	}
	if errno, _, _ := regSetValueEx.Call(uintptr(k), uintptr(unsafe.Pointer(name)), 0, uintptr(kind), uintptr(unsafe.Pointer(&text[0])), uintptr(2*len(text))); errno != 0 {
		return false, syscall.Errno(errno)
	}
	return true, nil
}

// tellWindows tells every window that the environment changed, so that a
// terminal opened next has the new Path. A window that hangs is skipped, any
// other given a second; what they answer changes nothing.
func tellWindows() {
	const broadcast, settingChange, abortIfHung = 0xffff, 0x1a, 0x2 // HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG
	what, _ := syscall.UTF16PtrFromString("Environment")
	_, _, _ = sendMessageTimeout.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(what)), abortIfHung, 1000, 0)
}
