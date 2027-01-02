package aitool

import (
	"os"
	"path/filepath"
	"strings"
)

// runnable is the program file stands for, "" when there is none: the file
// itself when it names an .exe or a .cmd, else the one of the two beside it.
func runnable(file string) string {
	tries := []string{file + ".exe", file + ".cmd"}
	if ext := filepath.Ext(file); strings.EqualFold(ext, ".exe") || strings.EqualFold(ext, ".cmd") {
		tries = []string{file}
	}
	for _, f := range tries {
		if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() {
			return f
		}
	}
	return ""
}
