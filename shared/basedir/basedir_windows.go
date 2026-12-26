//go:build windows

package basedir

// Data returns the per-user data base directory. LOCALAPPDATA must hold a
// path with a drive or a UNC share; a drive-relative value such as C:rel is
// not absolute.
func Data(env Env) (string, error) { return below(VarLocalAppData, env.LocalAppData) }

// Cache returns the per-user cache base directory, the same one.
func Cache(env Env) (string, error) { return below(VarLocalAppData, env.LocalAppData) }

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(VarLocalAppData, env.LocalAppData, "Programs") }
