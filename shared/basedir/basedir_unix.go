//go:build unix

package basedir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// home is the user's home directory and the variable that names it.
func home(env Env) (name, dir string) { return varHome, env.Home }

// ProgramsInHome is the per-user programs base directory, below the home.
const ProgramsInHome = ".local/bin"

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(varHome, env.Home, ProgramsInHome) }

func Hide(string) error { return nil }

func userDirs(base, config string) ([]string, error) {
	dirs := []string{filepath.Join(base, "Desktop"), filepath.Join(base, "Documents"), filepath.Join(base, "Downloads")}
	if runtime.GOOS != "linux" {
		return dirs, nil
	}
	if !filepath.IsAbs(config) {
		config = filepath.Join(base, ".config")
	}
	file := filepath.Join(config, "user-dirs.dirs")
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	keys := map[string]int{"XDG_DESKTOP_DIR": 0, "XDG_DOCUMENTS_DIR": 1, "XDG_DOWNLOAD_DIR": 2}
	for line := range strings.Lines(string(data)) {
		key, value, _ := strings.Cut(line, "=")
		i, ok := keys[strings.TrimSpace(key)]
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
			return nil, fmt.Errorf("invalid %s in %s", key, file)
		}
		dir := strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, "$", "\\`", "`").Replace(value[1 : len(value)-1])
		if dir == "$HOME" || strings.HasPrefix(dir, "$HOME/") {
			dir = filepath.Join(base, strings.TrimPrefix(dir, "$HOME"))
		}
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("invalid %s in %s", key, file)
		}
		dirs[i] = filepath.Clean(dir)
	}
	return dirs, nil
}
