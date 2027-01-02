package basedir

import (
	"strconv"
	"syscall"
	"unsafe"
)

// FolderID is the number the system gives the folder at path, which stays with
// it when it is renamed or moved on its volume; "" when it cannot be had.
func FolderID(path string) string {
	var st syscall.Stat_t
	if syscall.Stat(path, &st) != nil {
		return ""
	}
	return strconv.FormatUint(st.Ino, 10)
}

// FolderPath is where the folder numbered id is now on the volume that holds
// near, "" when it cannot be had. A number means nothing without its volume.
func FolderPath(near, id string) string {
	number, err := strconv.ParseUint(id, 10, 64)
	var volume syscall.Statfs_t
	if err != nil || syscall.Statfs(near, &volume) != nil {
		return ""
	}
	path := make([]byte, 1024) // MAXPATHLEN
	// Neither os nor syscall has a function for this call, only its number.
	n, _, errno := syscall.Syscall6(syscall.SYS_FSGETPATH, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)),
		uintptr(unsafe.Pointer(&volume.Fsid)), uintptr(number), 0, 0)
	if errno != 0 {
		return ""
	}
	return string(path[:n-1]) // the length counts the closing NUL
}
