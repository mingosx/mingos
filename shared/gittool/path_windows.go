package gittool

import (
	"syscall"
	"unsafe"
)

const ext = ".exe"

func Find(pathList string, env []string) (string, error) {
	git, failure := run(pathList, env, false, "git", "--version")
	if failure == nil {
		return git, nil
	}
	read := syscall.NewLazyDLL("advapi32.dll").NewProc("RegGetValueW")
	path, _ := syscall.UTF16PtrFromString("Path")
	for _, root := range []uintptr{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		key := "Environment"
		if root == syscall.HKEY_LOCAL_MACHINE {
			key = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
		}
		name, _ := syscall.UTF16PtrFromString(key)
		var buf [32768]uint16
		size := uint32(unsafe.Sizeof(buf))
		status, _, _ := read.Call(root, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(path)),
			2 /* RRF_RT_REG_SZ */, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if status != 0 && syscall.Errno(status) != syscall.ERROR_FILE_NOT_FOUND {
			failure = Unavailable.Fail(nil, "looking for Git in %s: %v", key, syscall.Errno(status))
			continue
		}
		if git, err := run(syscall.UTF16ToString(buf[:]), env, false, "git", "--version"); err == nil {
			return git, nil
		} else if err != missing {
			failure = err
		}
	}
	return "", failure
}
