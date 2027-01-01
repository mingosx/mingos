//go:build unix

package basedir

// home is the user's home directory and the variable that names it.
func home(env Env) (name, dir string) { return varHome, env.Home }

// ProgramsInHome is the per-user programs base directory, below the home.
const ProgramsInHome = ".local/bin"

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(varHome, env.Home, ProgramsInHome) }

func Hide(string) error { return nil }
