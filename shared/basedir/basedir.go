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
//
// It also finds a folder again by the number the system gives it (FolderID,
// FolderPath), and tells a bin (InTrash).
package basedir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const MarkDir = ".mingos"
const SystemGit = "/usr/bin/git"

// Defaults reads macOS's preferences.
const Defaults = "/usr/bin/defaults"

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

// Check rejects home itself and marks directories where only registration is allowed.
func Check(env Env, real string) (canAdd, canCreate bool, err error) {
	_, base := home(env)
	dirs := []string{base, filepath.Join(base, "Desktop"), filepath.Join(base, "Documents"), filepath.Join(base, "Downloads")}
	if runtime.GOOS == "windows" && filepath.IsAbs(env.OneDrive) {
		dirs = append(dirs, env.OneDrive)
	}
	for _, dir := range dirs {
		target, err := os.Stat(dir)
		if err != nil && !os.IsNotExist(err) {
			return false, false, err
		}
		for p := real; target != nil; p = filepath.Dir(p) {
			info, err := os.Stat(p)
			if err != nil && !os.IsNotExist(err) {
				return false, false, err
			}
			if os.SameFile(info, target) {
				return dir != base, false, nil
			}
			if dir == base || p == filepath.Dir(p) {
				break
			}
		}
	}
	return true, true, nil
}

// InTrash says path lies in the bin of some system. What was thrown away is
// still there, and answers to its number, yet is not where it was put to use.
func InTrash(path string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(path), "/"), func(part string) bool {
		return strings.EqualFold(part, ".Trash") || strings.EqualFold(part, ".Trashes") || strings.EqualFold(part, "$Recycle.Bin")
	})
}

// Preserve .. until existing links are resolved. A missing directory
// followed by .. cannot be traversed, so leave that failure to the system.
func Physical(name string) (string, error) {
	for len(name) > len(filepath.VolumeName(name))+1 && os.IsPathSeparator(name[len(name)-1]) {
		name = name[:len(name)-1]
	}
	parent, leaf := filepath.Split(name)
	if _, err := os.Lstat(name); os.IsNotExist(err) && leaf != "" && leaf != ".." {
		dir, err := Physical(parent)
		return filepath.Join(dir, leaf), err
	}
	return filepath.EvalSymlinks(name)
}
