package basedir

import (
	"fmt"
	"syscall"
	"unsafe"
)

// home is the user's home directory and the variable that names it.
func home(env Env) (name, dir string) { return varUserProfile, env.UserProfile }

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(varLocalAppData, env.LocalAppData, "Programs") }

func Hide(dir string) error {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN)
}

func userDirs(_, _ string) ([]string, error) {
	get := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath")
	free := syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
	const dontVerify = 0x4000
	var dirs []string
	for _, id := range []syscall.GUID{
		{Data1: 0xb4bfcc3a, Data2: 0xdb2c, Data3: 0x424c, Data4: [8]byte{0xb0, 0x29, 0x7f, 0xe9, 0x9a, 0x87, 0xc6, 0x41}}, // Desktop
		{Data1: 0xfdd39ad0, Data2: 0x238f, Data3: 0x46af, Data4: [8]byte{0xad, 0xb4, 0x6c, 0x85, 0x48, 0x03, 0x69, 0xc7}}, // Documents
		{Data1: 0x374de290, Data2: 0x123f, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xc4, 0x92, 0x5e, 0x46, 0x7b}}, // Downloads
	} {
		var p *uint16
		hr, _, _ := get.Call(uintptr(unsafe.Pointer(&id)), dontVerify, 0, uintptr(unsafe.Pointer(&p)))
		defer free.Call(uintptr(unsafe.Pointer(p)))
		if hr != 0 {
			return nil, fmt.Errorf("SHGetKnownFolderPath: %#x", hr)
		}
		n := 0
		for *(*uint16)(unsafe.Add(unsafe.Pointer(p), 2*n)) != 0 {
			n++
		}
		dirs = append(dirs, syscall.UTF16ToString(unsafe.Slice(p, n)))
	}
	return dirs, nil
}
