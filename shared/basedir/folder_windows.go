package basedir

import (
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	openFileByID     = kernel32.NewProc("OpenFileById")
	getFinalPathName = kernel32.NewProc("GetFinalPathNameByHandleW")
)

// Sharing everything keeps our handles from blocking a rename or delete.
const shareAll = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE

func openFolder(path string) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return syscall.CreateFile(name, 0, shareAll, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

// FolderID is the number the system gives the folder at path, which stays with
// it when it is renamed or moved on its volume; "" when it cannot be had.
func FolderID(path string) string {
	h, err := openFolder(path)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	var info syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(h, &info) != nil {
		return ""
	}
	return strconv.FormatUint(uint64(info.FileIndexHigh)<<32|uint64(info.FileIndexLow), 10)
}

// FolderPath is where the folder numbered id is now on the volume that holds
// near, "" when it cannot be had. A number means nothing without its volume.
func FolderPath(near, id string) string {
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return ""
	}
	volume, err := openFolder(near)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(volume)
	// A FILE_ID_DESCRIPTOR of type FileIdType (0). Its union is as large as a
	// GUID, hence the room after the number.
	want := struct {
		size, kind uint32
		number     uint64
		_          [8]byte
	}{number: number}
	want.size = uint32(unsafe.Sizeof(want))
	// A synchronous handle needs SYNCHRONIZE; 0x80 is FILE_READ_ATTRIBUTES.
	r, _, _ := openFileByID.Call(uintptr(volume), uintptr(unsafe.Pointer(&want)), syscall.SYNCHRONIZE|0x80,
		shareAll, 0, syscall.FILE_FLAG_BACKUP_SEMANTICS)
	h := syscall.Handle(r)
	if h == syscall.InvalidHandle {
		return ""
	}
	defer syscall.CloseHandle(h)
	path := make([]uint16, 32768) // no Windows path is longer
	n, _, _ := getFinalPathName.Call(r, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if n == 0 {
		return ""
	}
	return strings.NewReplacer(`\\?\UNC\`, `\\`, `\\?\`, "").Replace(syscall.UTF16ToString(path[:n]))
}
