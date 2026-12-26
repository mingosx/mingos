//go:build unix

package install

import (
	"io/fs"
	"strings"
)

// rootWaits says whether the root that forwarded a word waits for the
// program it forwarded to: on Unix it has become that program.
const rootWaits = false

// removesRunning says whether the system removes the file of a program that
// is running.
const removesRunning = true

// runnable reports whether the file info describes would run by name:
// any execute bit set.
func runnable(info fs.FileInfo) bool { return info.Mode().Perm()&0o111 != 0 }

// replacing puts the temporary file of the program at target in its place:
// one rename, so target is the old file or the new one at every moment. A
// running program's file can be renamed over; the process keeps the old one.
func replacing(target string) []func() error { return []func() error{renaming(target)} }

// Quote spells p for a POSIX shell: as it is when it holds only
// characters the shell reads as themselves, else in single quotes.
func Quote(p string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+,:@%=", r)
	}
	if p != "" && strings.IndexFunc(p, func(r rune) bool { return !plain(r) }) < 0 {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}
