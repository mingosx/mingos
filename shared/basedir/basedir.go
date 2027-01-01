// Package basedir computes the directories every mingos program builds its
// per-user paths on: mingos's own (Mingos) and the one for the programs a user
// runs by name, shared with every other tool (Programs). They are fixed below
// the user's own directories: HOME on Unix (macOS and Linux), USERPROFILE and
// LOCALAPPDATA on Windows, where HOME is not looked at (Git Bash sets one of
// its own). It reads no environment by itself: the entry of each program has it
// read once (Read) and passes the values in.
//
// Each program builds its own paths on these; the system path fragments and
// the name of mingos's directory live here and nowhere else.
package basedir

import (
	"fmt"
	"path/filepath"
)

const MarkDir = ".mingos"
const SystemGit = "/usr/bin/git"

// Names of the environment variables read.
const (
	varHome         = "HOME"
	varLocalAppData = "LOCALAPPDATA"
	varUserProfile  = "USERPROFILE"
)

// Env holds the values the entry read; an empty string means the variable
// was unset or empty.
type Env struct {
	Home         string
	LocalAppData string
	UserProfile  string
}

// Read is the Env that getenv, the entry's os.Getenv, gives.
func Read(getenv func(string) string) Env {
	return Env{Home: getenv(varHome), LocalAppData: getenv(varLocalAppData), UserProfile: getenv(varUserProfile)}
}

// Mingos returns mingos's own directory, which holds everything of mingos but
// the command.
func Mingos(env Env) (string, error) {
	name, dir := home(env)
	return below(name, dir, MarkDir)
}

// below is dir, the value of the variable name, joined with elems. dir must
// be an absolute path — on Windows one with a drive or a UNC share, which a
// drive-relative value such as C:rel is not: there is nothing else to derive a
// directory from.
func below(name, dir string, elems ...string) (string, error) {
	switch {
	case dir == "":
		return "", fmt.Errorf("%s is unset or empty", name)
	case !filepath.IsAbs(dir):
		return "", fmt.Errorf("%s is not an absolute path: %q", name, dir)
	}
	return filepath.Join(append([]string{dir}, elems...)...), nil
}
