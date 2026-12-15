//go:build unix

package basedir

import (
	"fmt"
	"path/filepath"
)

// Data returns the per-user data base directory, as the XDG Base Directory
// specification defines it: XDG_DATA_HOME when it holds an absolute path,
// otherwise $HOME/.local/share. A relative XDG_DATA_HOME is invalid there
// and is ignored; Dir.Ignored says so. HOME must then be an absolute path:
// there is nothing else to derive the base from.
func Data(env Env) (Dir, error) {
	if filepath.IsAbs(env.XDGDataHome) {
		return Dir{Path: filepath.Clean(env.XDGDataHome), Source: VarXDGDataHome}, nil
	}
	var ignored string
	if env.XDGDataHome != "" {
		ignored = VarXDGDataHome
	}
	switch {
	case env.Home == "":
		return Dir{}, fmt.Errorf("%w: %s (and %s holds no absolute path)", ErrUnset, VarHome, VarXDGDataHome)
	case !filepath.IsAbs(env.Home):
		return Dir{}, fmt.Errorf("%w: %s=%q", ErrNotAbsolute, VarHome, env.Home)
	}
	return Dir{Path: filepath.Join(env.Home, ".local", "share"), Source: VarHome, Ignored: ignored}, nil
}

// Cache returns the per-user cache base directory, as the XDG Base
// Directory specification defines it: XDG_CACHE_HOME when it holds an
// absolute path, otherwise $HOME/.cache; a relative XDG_CACHE_HOME is
// ignored and Dir.Ignored says so.
//
// Stub left by the tester: no logic yet.
func Cache(env Env) (Dir, error) {
	return Dir{}, nil
}
