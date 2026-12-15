//go:build unix

package layout

// Current is the spelling of this system.
func Current() Spelling { return Unix() }

// Leftovers are the fixed names an interrupted run of the installer may
// leave beside target on this system; a later run clears exactly these.
func Leftovers(target string) []string { return []string{TempName(target)} }
