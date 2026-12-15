// Package layout says where the installer puts its files, below the base
// directories shared/basedir gives, and how the files of a release
// directory are named.
//
// Stub: not written yet.
package layout

// Spelling is where the installer's files go on one family of systems:
// each path is a list of path elements below a base directory.
type Spelling struct {
	Root      []string // below basedir.Programs: the root program
	Installer []string // below basedir.Data: the installer program
	Receipt   []string // below basedir.Data: the install record
	Lock      []string // below basedir.Cache: the side lock file
	Release   []string // below basedir.Cache: the fixed release directory
}

// Unix is the spelling on macOS and Linux.
func Unix() Spelling { return Spelling{} }

// Windows is the spelling on Windows. It is plain data, so it can be
// checked on any system.
func Windows() Spelling { return Spelling{} }

// ReleaseName is the file name of program built for goos and goarch in a
// release directory: <program>_<goos>_<goarch>, with .exe on Windows.
func ReleaseName(program, goos, goarch string) string { return "" }

// TempName is the one temporary file the installer writes next to target
// before it renames it into place: same directory, a fixed name, never
// ending in .json.
func TempName(target string) string { return "" }
