//go:build unix

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Intent 2026-12-27 贴一行就真装上 他要什么「装完新开窗口就能敲」; 测什么「干净家目录装完，起一个新的 zsh、bash…→ 敲得到」, 「已
// 有 `.profile`、不新建 `.bash_profile`、原来的配置仍生效」. Oracle: the system's own shells, started as its
// terminals start them (login shells on macOS, not on Linux) with only the
// home and the system's directories: they run the one installed, by its
// commit, and what the owner's file set is still set. Linux: bash alone, the
// file for zsh is the same as on macOS.
func TestANewWindowFindsTheInstalledCommand(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	type row struct{ name, shell, flags, file string }
	rows := []row{{"bash", "/bin/bash", "-ic", ""}}
	if runtime.GOOS == "darwin" {
		rows = []row{{"zsh", "/bin/zsh", "-lic", ""}, {"bash", "/bin/bash", "-lic", ""}, {"bash with a .profile", "/bin/bash", "-lic", ".profile"}}
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			owner := ""
			if r.file != "" {
				owner = "still set"
				w.writeFile(filepath.Join(w.home, r.file), []byte("export OWNER='still set'\n"), 0o644)
			}
			env := w.withPath("/usr/bin:/bin:/usr/sbin:/sbin", "SHELL="+r.shell, "TERM=dumb")
			dir := w.copyRelease(a)
			w.run(installerIn(dir), env, "install", "--from", dir).outcome(t, "installed")
			said := string(w.run(r.shell, env, r.flags, `echo "OWNER=$OWNER"; mingos --version`).stdout)
			if !strings.Contains(said, `"commit":"`+a.commit+`"`) || !strings.Contains(said, "OWNER="+owner+"\n") {
				t.Errorf("a new window says %q; want the commit %s and OWNER=%s", said, a.commit, owner)
			}
		})
	}
}
