//go:build windows

package layout

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/mingosx/mingos/root/contract"
)

// Exe ends a program's file name.
const Exe = ".exe"

const commandFile = contract.Name + `\` + contract.Name + Exe // below basedir.Programs

// aside is the name of an old file of target moved aside, with its number: a
// running program's file can be renamed, but neither replaced nor removed.
// The number has no bound, since any number of old programs may still run,
// and it ends the name, which so never ends in .json (see TempName).
func aside(target, number string) string {
	return "." + filepath.Base(target) + ".replaced." + number
}

// Asides are the old files of target moved aside and still there: those with
// exactly such a name, never a match by its beginning alone. In a directory
// that cannot be read none are found: what is done in it next says so.
func Asides(target string) []string {
	exactly := regexp.MustCompile("^" + regexp.QuoteMeta(aside(target, "")) + "[1-9][0-9]*$")
	entries, _ := os.ReadDir(filepath.Dir(target))
	var asides []string
	for _, e := range entries {
		if exactly.MatchString(e.Name()) {
			asides = append(asides, filepath.Join(filepath.Dir(target), e.Name()))
		}
	}
	return asides
}

// NextAside is where the next old file of target goes: the first number,
// from 1, that none has.
func NextAside(target string) string {
	for n := 1; ; n++ {
		p := filepath.Join(filepath.Dir(target), aside(target, strconv.Itoa(n)))
		if _, err := os.Lstat(p); err != nil { // not there; or not to be seen, and then the rename says why
			return p
		}
	}
}
