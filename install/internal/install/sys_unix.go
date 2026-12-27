//go:build unix

package install

import (
	"io/fs"
	"os"
	"syscall"
)

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = true

// runnable reports whether the file info describes would run by name:
// any execute bit set.
func runnable(info fs.FileInfo) bool { return info.Mode().Perm()&0o111 != 0 }

// OwnedByOther says the directory dir is somebody's other than root's.
func OwnedByOther(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.Sys().(*syscall.Stat_t).Uid != 0
}

// replacing puts target's temporary file in its place: one rename, so target
// is the old file or the new one at every moment. A running program's file
// can be renamed over; the process keeps the old one.
func replacing(target string) []func() error { return []func() error{renaming(target)} }
