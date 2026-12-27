//go:build windows

package basedir

// home is the user's home directory and the variable that names it.
func home(env Env) (name, dir string) { return varUserProfile, env.UserProfile }

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(varLocalAppData, env.LocalAppData, "Programs") }
