//go:build unix

package layout

const (
	rootFile      = "mingos" // below basedir.Programs
	installerFile = "mingos-install"
)

// Asides are the old files of target an install moved aside: none, a running
// program's file is replaced where it is.
func Asides(target string) ([]string, error) { return nil, nil }
