//go:build windows

package basedir

import (
	"fmt"
	"path/filepath"
)

// Data returns the per-user data base directory: %LOCALAPPDATA%, and only
// that — Windows takes no XDG variable. It must be an absolute path with a
// drive or a UNC share; a drive-relative value such as C:rel is not.
func Data(env Env) (Dir, error) { return localAppData(env) }

// Cache returns the per-user cache base directory: %LOCALAPPDATA% too,
// under the same rule.
func Cache(env Env) (Dir, error) { return localAppData(env) }

func localAppData(env Env) (Dir, error) {
	switch {
	case env.LocalAppData == "":
		return Dir{}, fmt.Errorf("%w: %s", ErrUnset, VarLocalAppData)
	case !filepath.IsAbs(env.LocalAppData):
		return Dir{}, fmt.Errorf("%w: %s=%q", ErrNotAbsolute, VarLocalAppData, env.LocalAppData)
	}
	return Dir{Path: filepath.Clean(env.LocalAppData), Source: VarLocalAppData}, nil
}

// Programs returns the per-user programs base directory:
// %LOCALAPPDATA%\Programs, under the same rule as Data.
func Programs(env Env) (Dir, error) {
	d, err := localAppData(env)
	if err != nil {
		return Dir{}, err
	}
	d.Path = filepath.Join(d.Path, "Programs")
	return d, nil
}
