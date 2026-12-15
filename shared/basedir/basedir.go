// Package basedir computes the base directories every mingos program builds
// its per-user paths on: one for data (Data), one for caches (Cache), one
// for the programs a user runs by name (Programs). It
// reads no environment itself: the entry of each program reads the
// variables named below once and passes them in.
//
// Each has one implementation per system family, picked by a //go:build
// line: one for Unix (macOS and Linux share it), one for Windows. Each
// program builds its own paths on the base; the system path fragments live
// here and nowhere else.
package basedir

import "errors"

// Names of the environment variables the entry reads and passes in.
// Dir.Source and Dir.Ignored carry these same names.
const (
	VarHome         = "HOME"
	VarXDGDataHome  = "XDG_DATA_HOME"
	VarXDGCacheHome = "XDG_CACHE_HOME"
	VarLocalAppData = "LOCALAPPDATA"
)

// Env holds the values the entry read; an empty string means the variable
// was unset or empty.
type Env struct {
	Home         string
	XDGDataHome  string
	XDGCacheHome string
	LocalAppData string
}

// Dir is a base directory and where it came from.
type Dir struct {
	Path    string // absolute
	Source  string // the variable Path was derived from: VarXDGDataHome, VarXDGCacheHome, VarHome or VarLocalAppData
	Ignored string // a variable that was set but not used (an XDG variable holding a relative path); "" when none
}

// Errors Data, Cache and Programs report, matched with errors.Is.
var (
	ErrUnset       = errors.New("basedir: required variable is unset or empty")
	ErrNotAbsolute = errors.New("basedir: variable is not an absolute path")
)
