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
	return xdg(VarXDGDataHome, env.XDGDataHome, env.Home, ".local", "share")
}

// Cache returns the per-user cache base directory, the same way:
// XDG_CACHE_HOME when it holds an absolute path (HOME is not needed then),
// otherwise $HOME/.cache; a relative XDG_CACHE_HOME is ignored and
// Dir.Ignored says so.
func Cache(env Env) (Dir, error) {
	return xdg(VarXDGCacheHome, env.XDGCacheHome, env.Home, ".cache")
}

// xdg applies the specification's rule for one base directory: the
// variable name holding value, else home joined with below.
func xdg(name, value, home string, below ...string) (Dir, error) {
	if filepath.IsAbs(value) {
		return Dir{Path: filepath.Clean(value), Source: name}, nil
	}
	d, err := underHome(home, below...)
	if err != nil {
		return Dir{}, fmt.Errorf("%w (and %s holds no absolute path)", err, name)
	}
	if value != "" {
		d.Ignored = name
	}
	return d, nil
}

// underHome is home joined with below; home must be an absolute path.
func underHome(home string, below ...string) (Dir, error) {
	switch {
	case home == "":
		return Dir{}, fmt.Errorf("%w: %s", ErrUnset, VarHome)
	case !filepath.IsAbs(home):
		return Dir{}, fmt.Errorf("%w: %s=%q", ErrNotAbsolute, VarHome, home)
	}
	return Dir{Path: filepath.Join(append([]string{home}, below...)...), Source: VarHome}, nil
}

// Programs returns the per-user programs base directory: $HOME/.local/bin.
// The XDG Base Directory specification names this directory but no
// variable for it, so only HOME counts; it must be an absolute path.
func Programs(env Env) (Dir, error) { return underHome(env.Home, ".local", "bin") }
