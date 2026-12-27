//go:build unix

package install

import "io/fs"

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = true

// inUse reports whether err, of a removal, may be a program still running.
func inUse(err error) bool { return false }

// runnable reports whether the file info describes would run by name:
// any execute bit set.
func runnable(info fs.FileInfo) bool { return info.Mode().Perm()&0o111 != 0 }

// replacing puts target's temporary file in its place: one rename, so target
// is the old file or the new one at every moment. A running program's file
// can be renamed over; the process keeps the old one.
func replacing(target string) []func() error { return []func() error{renaming(target)} }
