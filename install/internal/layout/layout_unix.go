//go:build unix

package layout

const (
	rootFile      = "mingos" // below basedir.Programs
	installerFile = "mingos-install"
)

// Leftovers are the fixed names an interrupted run of the installer may
// leave beside target on this system; a later run clears exactly these.
func Leftovers(target string) []string { return []string{TempName(target)} }
