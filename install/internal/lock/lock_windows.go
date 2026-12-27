//go:build windows

package lock

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

var createMutex = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")

// Hold is the same as on Unix (lock_unix.go), where a directory can be locked.
// Here it is a named object, there for as long as a process has it open: that
// it is there already says busy, and so does being denied it, when a process
// with more rights made it. Global: seen from every session of the machine. A
// name holds no backslash.
func Hold(home string) (letGo func(), busy bool) {
	name, _ := syscall.UTF16PtrFromString(`Global\mingos ` + strings.ReplaceAll(strings.ToLower(home), `\`, "/"))
	mutex, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	return func() { _ = syscall.CloseHandle(syscall.Handle(mutex)) },
		errors.Is(err, syscall.ERROR_ALREADY_EXISTS) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
