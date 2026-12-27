// Package basedir computes the base directories every mingos program builds
// its per-user paths on: one for data (Data), one for caches (Cache), one
// for the programs a user runs by name (Programs). They are fixed below one
// directory of the user's: HOME on Unix (macOS and Linux), LOCALAPPDATA on
// Windows. It reads no environment itself: the entry of each program reads
// the variables named below once and passes them in.
//
// Each program builds its own paths on the base; the system path fragments
// live here and nowhere else.
package basedir

import (
	"errors"
	"fmt"
	"path/filepath"
)

// Names of the environment variables the entry reads and passes in.
const (
	VarHome         = "HOME"
	VarLocalAppData = "LOCALAPPDATA"
	VarUserProfile  = "USERPROFILE"
)

// Env holds the values the entry read; an empty string means the variable
// was unset or empty.
type Env struct {
	Home         string
	LocalAppData string
	UserProfile  string
}

// Errors Data, Cache and Programs report, matched with errors.Is.
var (
	ErrUnset       = errors.New("basedir: required variable is unset or empty")
	ErrNotAbsolute = errors.New("basedir: variable is not an absolute path")
)

// below is dir, the value of the variable name, joined with elems. dir must
// be an absolute path: there is nothing else to derive a base from.
func below(name, dir string, elems ...string) (string, error) {
	switch {
	case dir == "":
		return "", fmt.Errorf("%w: %s", ErrUnset, name)
	case !filepath.IsAbs(dir):
		return "", fmt.Errorf("%w: %s=%q", ErrNotAbsolute, name, dir)
	}
	return filepath.Join(append([]string{dir}, elems...)...), nil
}
