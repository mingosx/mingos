//go:build unix

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Installed, mingos must be found by its name in a window opened next, and what
// the owner's start-up file set must still be set. The shells are started as the
// system's terminals start them: login shells on macOS, not on Linux.
func TestANewWindowFindsTheInstalledCommand(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	type row struct{ name, shell, flags, file, owner string }
	rows := []row{{"bash", "/bin/bash", "-ic", "", ""}}
	if runtime.GOOS == "darwin" {
		rows = []row{{"zsh", "/bin/zsh", "-lic", "", ""}, {"bash", "/bin/bash", "-lic", "", ""}, {"bash with a .profile", "/bin/bash", "-lic", ".profile", "still set"}}
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			if r.file != "" {
				w.writeFile(filepath.Join(w.home, r.file), []byte("export OWNER='still set'\n"), 0o644)
			}
			env := w.withPath("/usr/bin:/bin:/usr/sbin:/sbin", "SHELL="+r.shell, "TERM=dumb")
			dir := w.copyRelease(a)
			w.run(installerIn(dir), env, "install", "--from", dir).outcome(t, "installed")
			said := string(w.run(r.shell, env, r.flags, `echo "OWNER=$OWNER"; mingos --version`).stdout)
			if !strings.Contains(said, `"commit":"`+a.commit+`"`) || !strings.Contains(said, "OWNER="+r.owner+"\n") {
				t.Errorf("a new window says %q; want the commit %s and OWNER=%s", said, a.commit, r.owner)
			}
		})
	}
}
