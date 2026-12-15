//go:build windows

package g

// Breaks, on Windows only.
func Win() { go Work() } // want
