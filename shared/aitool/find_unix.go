//go:build unix

package aitool

import "os"

// runnable is file when it is a program to run, "" otherwise.
func runnable(file string) string {
	if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
		return file
	}
	return ""
}
