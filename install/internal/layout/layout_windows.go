//go:build windows

package layout

// Current is the spelling of this system.
func Current() Spelling { return Windows() }

// Leftovers are the fixed names an interrupted run of the installer may
// leave beside target on this system; a later run clears exactly these.
// On Windows a replaced program is first moved aside (AsideName): a
// running program's file can be renamed but not replaced or removed.
func Leftovers(target string) []string { return []string{TempName(target), AsideName(target)} }
