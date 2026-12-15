//go:build darwin

package testseal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"
)

// The sysctl that reads another process's arguments: CTL_KERN,
// KERN_PROCARGS2, pid (<sys/sysctl.h>).
const (
	ctlKern       = 1
	kernProcargs2 = 49
)

// processArgs returns the argument vector of the process pid, as the kernel
// keeps it: argc as a 32-bit integer, the executable path, padding, then
// argc NUL-terminated arguments.
func processArgs(pid int) ([]string, error) {
	mib := [3]int32{ctlKern, kernProcargs2, int32(pid)}
	var size uintptr
	if err := sysctl(mib[:], nil, &size); err != nil {
		return nil, err
	}
	buf := make([]byte, size)
	if err := sysctl(mib[:], &buf[0], &size); err != nil {
		return nil, err
	}
	buf = buf[:size]
	if len(buf) < 4 {
		return nil, errors.New("kern.procargs2: short reply")
	}
	argc := int(binary.LittleEndian.Uint32(buf))
	rest := buf[4:]
	path := bytes.IndexByte(rest, 0)
	if path < 0 {
		return nil, errors.New("kern.procargs2: no executable path")
	}
	rest = bytes.TrimLeft(rest[path:], "\x00")
	args := make([]string, 0, argc)
	for range argc {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			return nil, errors.New("kern.procargs2: arguments cut short")
		}
		args = append(args, string(rest[:end]))
		rest = rest[end+1:]
	}
	return args, nil
}

func sysctl(mib []int32, old *byte, size *uintptr) error {
	_, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)),
		uintptr(unsafe.Pointer(old)), uintptr(unsafe.Pointer(size)), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
