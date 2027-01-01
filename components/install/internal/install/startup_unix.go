//go:build unix

package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
)

// exportLine puts the command's directory on PATH, last, so that no command
// the user has changes its meaning. An uninstall knows the line by all of it:
// every later version has to know it again, letter for letter.
const exportLine = `export PATH="$PATH:$HOME/` + basedir.ProgramsInHome + `" # mingos`

// programsDir is the command's directory as a person writes it.
const programsDir = "~/" + basedir.ProgramsInHome

// bashLogin are the files of which bash reads the first there is when it is a
// login shell, as in every terminal window of macOS.
var bashLogin = []string{".bash_profile", ".bash_login", ".profile"}

// startUpFiles are all the files an install may add its line to, in the home.
var startUpFiles = append([]string{".zshrc", ".bashrc"}, bashLogin...)

// startUpFileOf is the one a new window of the user's shell reads; "" when
// mingos knows none in the home, since a line in one that is not read helps
// nobody.
func startUpFileOf(c Config) string {
	switch shell := filepath.Base(c.Shell); {
	case shell == "zsh" && (c.ZDotDir == "" || sameFile(c.ZDotDir, c.Places.Home)):
		return ".zshrc"
	case shell == "bash" && runtime.GOOS == "darwin":
		// Made beside a .profile, a .bash_profile would hide it from bash.
		there := slices.IndexFunc(bashLogin, func(name string) bool {
			_, err := os.Stat(filepath.Join(c.Places.Home, name))
			return err == nil
		})
		if there < 0 {
			return ".bash_profile"
		}
		return bashLogin[there]
	case shell == "bash":
		return ".bashrc"
	}
	return ""
}

// addToPath has new windows find the command by name, unless this one's PATH
// has its directory already: then it is the user who put it there. It returns
// what to tell the user, "" when there is nothing to do.
func addToPath(c Config) string {
	if onPath, _ := lookPath(c.PathList, c.Places.Command().Path); onPath {
		return ""
	}
	name, why := startUpFileOf(c), "your shell reads no start-up file that mingos knows"
	if name != "" {
		added, err := addLine(filepath.Join(c.Places.Home, name))
		switch {
		case err == nil && added:
			return "Added " + programsDir + " to PATH in ~/" + name + openWindow
		case err == nil:
			return "~/" + name + " already adds " + programsDir + " to PATH" + openWindow +
				"\nhint: if it is still not found, your shell reads another start-up file: move the line that ends in # mingos there"
		}
		why = "~/" + name + " could not be changed: " + reason(err)
	}
	return "warning: mingos is not on your PATH, and " + why +
		"\nhint: add this line to your shell's start-up file, then open a new terminal window\n      " + exportLine
}

// addLine adds the line to the end of the file at path, in one write, unless
// it is in there.
func addLine(path string) (added bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	text, line := string(data), exportLine+"\n"
	if withoutLine(text) != text {
		return false, nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		line = "\n" + line
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return false, err
	}
	_, err = f.WriteString(line)
	return true, errors.Join(err, f.Close())
}

// withoutLine is text without the line, which its owner may have moved.
func withoutLine(text string) string {
	lines := slices.DeleteFunc(strings.SplitAfter(text, "\n"), func(l string) bool { return strings.TrimSuffix(l, "\n") == exportLine })
	return strings.Join(lines, "")
}

// startUpPath is where the start-up file name really is: a link is followed,
// so that it stays one when the file is replaced.
func startUpPath(c Config, name string) string {
	path := filepath.Join(c.Places.Home, name)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	return path
}

// clearPathLeftovers are the steps that take away the temporary files a
// stopped uninstall may have left beside the start-up files.
func clearPathLeftovers(c Config) []func() error {
	var steps []func() error
	for _, name := range startUpFiles {
		steps = append(steps, func() error { return tryRemove(layout.TempName(startUpPath(c, name))) })
	}
	return steps
}

// takeOffPath are the steps that take the line out of every start-up file,
// whichever shell the user has by now. No uninstall fails by it: tell says
// where the line stays, and why.
func takeOffPath(c Config, tell func(string)) []func() error {
	var steps []func() error
	for _, name := range startUpFiles {
		steps = append(steps, func() error {
			path := startUpPath(c, name)
			data, err := os.ReadFile(path)
			rest := withoutLine(string(data))
			switch {
			case errors.Is(err, fs.ErrNotExist), err == nil && rest == string(data):
				return nil
			case err == nil && inUse(filepath.Dir(c.Places.Command().Path)):
				tell("~/" + name + " still adds " + programsDir + " to PATH: that directory is not empty, and what is in it may need the line")
				return nil
			case err == nil:
				err = replaceText(path, rest)
			}
			if err != nil {
				tell("warning: ~/" + name + " could not be changed: " + reason(err) +
					"\nhint: take this line out of it, if it is there\n      " + exportLine)
			}
			return nil
		})
	}
	return steps
}

// replaceText has the file at path hold text, its mode as it was: written
// beside it and renamed over it, so that it is whole at every moment. Stopped
// between the two, the next run clears the temporary file (clearPathLeftovers).
func replaceText(path, text string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := layout.TempName(path)
	err = errors.Join(writeNew(tmp, []byte(text), info.Mode().Perm()), os.Chmod(tmp, info.Mode().Perm())) // whatever the umask
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp) // the error to report is the one above
	}
	return err
}

// inUse says other programs may lie in dir, found by the line alone.
func inUse(dir string) bool {
	entries, err := os.ReadDir(dir)
	return len(entries) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist)
}

// reason is what the system said, without the path it said it of.
func reason(err error) string {
	if errno, is := errors.AsType[syscall.Errno](err); is {
		return errno.Error()
	}
	return err.Error()
}
