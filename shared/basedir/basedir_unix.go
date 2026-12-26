//go:build unix

package basedir

// Data returns the per-user data base directory.
func Data(env Env) (string, error) { return below(VarHome, env.Home, ".local", "share") }

// Cache returns the per-user cache base directory.
func Cache(env Env) (string, error) { return below(VarHome, env.Home, ".cache") }

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(VarHome, env.Home, ".local", "bin") }
