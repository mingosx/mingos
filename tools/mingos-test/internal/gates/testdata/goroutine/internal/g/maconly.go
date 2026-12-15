//go:build darwin

package g

// Breaks, on macOS only.
func Mac() { go Work() } // want
