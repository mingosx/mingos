//go:build unix

package install

// The line an install adds to a start-up file and an uninstall takes out
// again (intent 2026-12-27 贴一行就真装上 怎么做「装完能敲」). That a new shell then finds the
// command is tested with real shells, in cmd/mingos-install.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// pathLine is the line, written out from the intent: every later version has
// to know it again.
const pathLine = `export PATH="$PATH:$HOME/.local/bin" # mingos` + "\n"

// startUp gives the home dir a zsh and its start-up file.
func startUp(t *testing.T, dir string, c Config) Config {
	t.Helper()
	c.Home, c.Shell = dir, "/bin/zsh"
	if p := filepath.Join(dir, startUpFile); !there(p) {
		write(t, p, "alias ll='ls -l'\n")
	}
	return c
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// onPath is how many times the line stands in the start-up file.
func (c Config) onPath(t *testing.T) int {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(c.Home, startUpFile))
	return strings.Count(string(data), pathLine)
}

// bare is an empty home whose user has shell.
func bare(t *testing.T, shell string) Config {
	t.Helper()
	dir := t.TempDir()
	c := configOf(t, dir)
	c.Home, c.Shell = dir, shell
	return c
}

func (c Config) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.Home, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// Intent 2026-12-27 贴一行就真装上 怎么做「写哪个是一张表」; 测什么「已经配好的电脑一个字不动」. Oracle: by hand
// per row, the one file that gets the line, "" for none; every other start-up
// file as it was, none made; and the hint names that file, without the line,
// which is there to be pasted only when it was not written. An uninstall, from
// another shell by then, takes the line out of whichever file it is in.
func TestTheLineGoesIntoTheFileTheNextShellReads(t *testing.T) {
	names := []string{".zshrc", ".bashrc", ".bash_profile", ".bash_login", ".profile"}
	type row struct {
		name, shell string
		have        []string
		want        string
		more        func(*Config)
	}
	rows := []row{
		{"zsh", "/bin/zsh", nil, ".zshrc", nil},
		{"zsh from elsewhere, bash's files there", "/opt/homebrew/bin/zsh", []string{".bashrc", ".profile"}, ".zshrc", nil},
		{"zsh, ZDOTDIR the home itself", "/bin/zsh", nil, ".zshrc", func(c *Config) { c.ZDotDir = c.Home }},
		{"on PATH already, spelled another way", "/bin/zsh", []string{".zshrc"}, "", func(c *Config) {
			c.PathList = "/usr/bin:" + filepath.Dir(c.Places.Root.Path) + "/"
		}},
	}
	if runtime.GOOS == "darwin" { // its terminals start login shells
		rows = append(rows,
			row{"bash, no file", "/bin/bash", nil, ".bash_profile", nil},
			row{"bash, .bashrc alone", "/bin/bash", []string{".bashrc"}, ".bash_profile", nil},
			row{"bash, .profile", "/bin/bash", []string{".profile"}, ".profile", nil},
			row{"bash, .bash_login before .profile", "/bin/bash", []string{".bash_login", ".profile"}, ".bash_login", nil},
			row{"bash, .bash_profile before all", "/bin/bash", names[1:], ".bash_profile", nil})
	} else {
		rows = append(rows, row{"bash", "/bin/bash", []string{".profile"}, ".bashrc", nil})
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			c := bare(t, r.shell)
			for _, name := range r.have {
				write(t, filepath.Join(c.Home, name), "# "+name+"\n")
			}
			if r.more != nil {
				if err := os.MkdirAll(filepath.Dir(c.Places.Root.Path), 0o755); err != nil {
					t.Fatal(err)
				}
				r.more(&c)
			}
			got, err := Install(c.of("A"), releaseOf("A"))
			if err != nil {
				t.Fatal(err)
			}
			hold := func(when, added string) {
				t.Helper()
				for _, name := range names {
					want := ""
					if slices.Contains(r.have, name) {
						want = "# " + name + "\n"
					}
					if name == r.want {
						want += added
					}
					if is := c.read(t, name); is != want || name != r.want && there(filepath.Join(c.Home, name)) != (want != "") {
						t.Errorf("%s, %s holds %q; want %q", when, name, is, want)
					}
				}
			}
			hold("installed", pathLine)
			if r.want != "" && !strings.Contains(got.PathHint, "/"+r.want) || strings.Contains(got.PathHint, strings.TrimSpace(pathLine)) || (got.PathHint == "") != (r.want == "") {
				t.Errorf("path_hint %q; want it to name %q and not ask to paste the line", got.PathHint, r.want)
			}
			c.Shell = "/usr/bin/fish"
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			hold("uninstalled", "")
		})
	}
}

// Intent 2026-12-27 贴一行就真装上 测什么「他自己的每一个字」「判法只有三句」: 「连装三次只有一行」. Oracle: a
// start-up file as its owner left it, mode 0600, itself or behind a link;
// after three installs it holds the owner's text and the line once, the
// second and third already_installed; after an uninstall the owner's text,
// with a newline at its end at most added, the mode and the link as they
// were, and nothing beside the file.
func TestWhatTheOwnerWroteStaysToTheLetter(t *testing.T) {
	for name, r := range map[string]struct{ before, installed, after string }{
		"empty":                          {"", pathLine, ""},
		"no newline at its end":          {"a=1\nb=2", "a=1\nb=2\n" + pathLine, "a=1\nb=2\n"},
		"CRLF":                           {"a=1\r\nb=2\r\n", "a=1\r\nb=2\r\n" + pathLine, "a=1\r\nb=2\r\n"},
		"the line in its middle":         {"a=1\n" + pathLine + "b=2\n", "a=1\n" + pathLine + "b=2\n", "a=1\nb=2\n"},
		"the line, changed by its owner": {"# " + pathLine + "b=2\n", "# " + pathLine + "b=2\n" + pathLine, "# " + pathLine + "b=2\n"},
	} {
		for _, linked := range []bool{false, true} {
			t.Run(map[bool]string{false: name, true: name + ", behind a link"}[linked], func(t *testing.T) {
				c := bare(t, "/bin/zsh")
				file := filepath.Join(c.Home, ".zshrc")
				if linked {
					link := file
					file = filepath.Join(c.Home, "dotfiles", "zshrc")
					if err := errors.Join(os.Mkdir(filepath.Dir(file), 0o755), os.Symlink("dotfiles/zshrc", link)); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(file, []byte(r.before), 0o600); err != nil {
					t.Fatal(err)
				}
				looks := func(when, want string) {
					t.Helper()
					info, err := os.Lstat(file)
					if err != nil {
						t.Fatal(err)
					}
					if is := c.read(t, ".zshrc"); info.Mode() != 0o600 || is != want {
						t.Errorf("%s: %v holding %q; want -rw------- and %q", when, info.Mode(), is, want)
					}
					if target, _ := os.Readlink(filepath.Join(c.Home, ".zshrc")); linked && target != "dotfiles/zshrc" {
						t.Errorf("%s: the link leads to %q", when, target)
					}
				}
				for _, want := range []Outcome{Installed, AlreadyInstalled, AlreadyInstalled} {
					if got, err := Install(c.of("A"), releaseOf("A")); err != nil || got.Outcome != want {
						t.Fatalf("install: %q, %v; want %q", got.Outcome, err, want)
					}
					looks("installed", r.installed)
				}
				if got, err := Uninstall(c); err != nil || got.PathHint != "" {
					t.Errorf("uninstall: path_hint %q, %v; want neither", got.PathHint, err)
				}
				looks("uninstalled", r.after)
				if beside, err := os.ReadDir(filepath.Dir(file)); err != nil || linked && len(beside) != 1 {
					t.Errorf("beside the file: %v (%v)", beside, err)
				}
			})
		}
	}
}

// Intent 2026-12-27 贴一行就真装上 测什么「写不进不算装失败」: 「装成、退 0、不报已加、给出那一行」. Oracle: per
// row a start-up file that cannot take the line, or none that is known to be
// read; the install goes through, the home but for mingos's own as it was,
// and the hint holds the line to paste.
func TestAnInstallThatCannotAddTheLineGivesIt(t *testing.T) {
	for name, set := range map[string]func(c *Config) error{
		"read-only": func(c *Config) error {
			return os.WriteFile(filepath.Join(c.Home, ".zshrc"), []byte("a=1\n"), 0o444)
		},
		"a link into a directory that is not there": func(c *Config) error {
			return os.Symlink("gone/zshrc", filepath.Join(c.Home, ".zshrc"))
		},
		"a shell mingos does not know": func(c *Config) error { c.Shell = "/usr/bin/fish"; return nil },
		"ZDOTDIR elsewhere":            func(c *Config) error { c.ZDotDir = filepath.Join(c.Home, "zsh"); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			c := bare(t, "/bin/zsh")
			if err := set(&c); err != nil {
				t.Fatal(err)
			}
			before := tree(t, c.Home)
			got, err := Install(c.of("A"), releaseOf("A"))
			if err != nil || got.Outcome != Installed {
				t.Fatalf("got %q, %v; want %q", got.Outcome, err, Installed)
			}
			if !strings.Contains(got.PathHint, strings.TrimSpace(pathLine)) {
				t.Errorf("path_hint %q; want the line to paste in it", got.PathHint)
			}
			after := tree(t, c.Home)
			for p := range after {
				if strings.HasPrefix(p, c.own()) || strings.HasPrefix(p, filepath.Join(c.Home, ".local")) {
					delete(after, p)
				}
			}
			sameTree(t, before, after)
		})
	}
}

// Intent 2026-12-27 贴一行就真装上 他要什么「`~/.local/bin` 里还有别家的程序，那一行留着并说一声；空了才删」; 怎么做「撤不掉不算
// 卸载失败，说出在哪」. Oracle: the line still there once; the uninstall answers
// uninstalled all the same, and its result, as the caller gets it, names the
// file.
func TestAnUninstallThatLeavesTheLineSaysWhere(t *testing.T) {
	for name, then := range map[string]func(t *testing.T, c Config){
		"another program's command in the directory": func(t *testing.T, c Config) {
			write(t, filepath.Join(filepath.Dir(c.Places.Root.Path), "agy"), "#!/bin/sh\n")
		},
		"the file in a directory nobody may write to": func(t *testing.T, c Config) {
			dir := filepath.Join(c.Home, "dotfiles")
			link := filepath.Join(c.Home, ".zshrc")
			if err := errors.Join(os.Mkdir(dir, 0o755), os.Rename(link, filepath.Join(dir, "zshrc")), os.Symlink("dotfiles/zshrc", link), os.Chmod(dir, 0o555)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			put(t, c, releaseOf("A"))
			then(t, c)
			got, err := Uninstall(c)
			if err != nil || got.Outcome != Uninstalled {
				t.Errorf("got %q, %v; want %q", got.Outcome, err, Uninstalled)
			}
			if n := c.onPath(t); n != 1 {
				t.Errorf("the line is there %d times; want once", n)
			}
			printed, _ := json.Marshal(got)
			var said struct {
				PathHint string `json:"path_hint"`
			}
			if err := json.Unmarshal(printed, &said); err != nil || !strings.Contains(said.PathHint, "/.zshrc") {
				t.Errorf("path_hint %q (%v); want it to name .zshrc", said.PathHint, err)
			}
		})
	}
}
