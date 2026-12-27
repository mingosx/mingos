//go:build windows

package layout

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	rootFile      = `mingos\mingos.exe` // below basedir.Programs
	installerFile = "mingos-install.exe"
)

// asidePrefix and a number, counted from 1, are the name of an old file of
// target moved aside: a running program's file can be renamed, but neither
// replaced nor removed. The number has no bound, since any number of old
// programs may still run, and it ends the name, which so never ends in .json
// (see TempName).
func asidePrefix(target string) string { return "." + filepath.Base(target) + ".replaced." }

// Asides are the old files of target moved aside and still there: those
// with exactly such a name, never a match by its beginning alone.
func Asides(target string) ([]string, error) {
	dir := filepath.Dir(target)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // which a file in the directory's place is too
		return nil, err
	}
	var asides []string
	for _, e := range entries {
		number, is := strings.CutPrefix(e.Name(), asidePrefix(target))
		if n, err := strconv.Atoi(number); is && err == nil && n > 0 && strconv.Itoa(n) == number {
			asides = append(asides, filepath.Join(dir, e.Name()))
		}
	}
	return asides, nil
}

// NextAside is a name for the next old file of target, one that none has.
func NextAside(target string) (string, error) {
	taken, err := Asides(target)
	if err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		p := filepath.Join(filepath.Dir(target), asidePrefix(target)+strconv.Itoa(n))
		if !slices.Contains(taken, p) {
			return p, nil
		}
	}
}
