//go:build linux

package g

// Breaks, on Linux only.
func Lin() { go Work() } // want
