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
	"os"
	"path/filepath"
	"runtime"
)

const MarkDir = ".mingos"
const SystemGit = "/usr/bin/git"

// Names of the environment variables read.
const (
	varHome         = "HOME"
	varLocalAppData = "LOCALAPPDATA"
	varUserProfile  = "USERPROFILE"
	varOneDrive     = "OneDrive"
)

// Env holds the values the entry read; an empty string means the variable
// was unset or empty.
type Env struct {
	Home         string
	LocalAppData string
	UserProfile  string
	OneDrive     string
}

// Read is the Env that getenv, the entry's os.Getenv, gives.
func Read(getenv func(string) string) Env {
	return Env{Home: getenv(varHome), LocalAppData: getenv(varLocalAppData), UserProfile: getenv(varUserProfile), OneDrive: getenv(varOneDrive)}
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

// Check resolves abs for registration. Home itself has no usable path.
func Check(env Env, abs string) (real string, protected bool, err error) {
	_, base := home(env)
	dirs := []string{base, filepath.Join(base, "Desktop"), filepath.Join(base, "Documents"), filepath.Join(base, "Downloads")}
	if runtime.GOOS == "windows" && filepath.IsAbs(env.OneDrive) {
		dirs = append(dirs, env.OneDrive)
	}
	real, err = physical(abs)
	if err != nil {
		return "", false, err
	}
	for _, dir := range dirs {
		root, err := physical(dir)
		if err != nil {
			return "", false, err
		}
		target, err := os.Stat(root)
		if err != nil && !os.IsNotExist(err) {
			return "", false, err
		}
		for p := real; ; p = filepath.Dir(p) {
			info, err := os.Stat(p)
			if err != nil && !os.IsNotExist(err) {
				return "", false, err
			}
			if p == root || os.SameFile(info, target) {
				if dir == base {
					return "", false, nil
				}
				return real, true, nil
			}
			if dir == base || p == filepath.Dir(p) {
				break
			}
		}
	}
	return real, false, nil
}

// Resolve existing parents, failing on a dangling link.
func physical(name string) (string, error) {
	if _, err := os.Lstat(name); os.IsNotExist(err) && name != filepath.Dir(name) {
		dir, err := physical(filepath.Dir(name))
		return filepath.Join(dir, filepath.Base(name)), err
	}
	return filepath.EvalSymlinks(name)
}
