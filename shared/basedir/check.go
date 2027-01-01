package basedir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Check returns the real path, empty for home itself or a program location.
// A protected user folder permits registration only.
func Check(env Env, xdgConfigHome, abs string) (real string, protected bool, err error) {
	own, err := Mingos(env)
	if err != nil {
		return "", false, err
	}
	programs, err := Programs(env)
	if err != nil {
		return "", false, err
	}
	base := filepath.Dir(own)
	dirs, err := userDirs(base, xdgConfigHome)
	if err != nil {
		return "", false, err
	}
	real, err = physical(abs)
	if err != nil {
		return "", false, err
	}
	for _, dir := range append([]string{base, own, programs}, dirs...) {
		root, err := physical(dir)
		if err != nil {
			return "", false, err
		}
		target := real
		if runtime.GOOS == "darwin" {
			root, target = strings.ToLower(root), strings.ToLower(target)
		}
		rel, err := filepath.Rel(root, target)
		if err == nil && (rel == "." || dir != base && filepath.IsLocal(rel)) {
			if dir == base || dir == own || dir == programs {
				return "", false, nil
			}
			return real, true, nil
		}
	}
	return real, false, nil
}

// Stop at the last existing component, including a dangling link: resolving
// that link must fail rather than treating it as a directory to create.
func physical(name string) (string, error) {
	if _, err := os.Lstat(name); os.IsNotExist(err) && name != filepath.Dir(name) {
		dir, err := physical(filepath.Dir(name))
		return filepath.Join(dir, filepath.Base(name)), err
	}
	return filepath.EvalSymlinks(name)
}
