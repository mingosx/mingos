//go:build unix

package install

// The line an install adds to a start-up file and an uninstall takes out again.
// Real shells read it in cmd/mingos-install.

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The line, written out: every later version has to know it again.
const pathLine = `export PATH="$PATH:$HOME/.local/bin" # mingos` + "\n"

// startUp gives the home dir a zsh and its start-up file.
func startUp(t *testing.T, dir string, c Config) Config {
	t.Helper()
	c.Shell = "/bin/zsh"
	if p := filepath.Join(dir, startUpFile); len(ownersOf(t, dir)) == 0 {
		write(t, p, "alias ll='ls -l'\n")
	}
	return c
}

// onPath is how many times the line stands in the start-up file.
func (c Config) onPath(t *testing.T) int {
	t.Helper()
	return strings.Count(ownersOf(t, c.Places.Home)[startUpFile], pathLine)
}

// files are what a home holds beside mingos, by path: a file's content, after
// its mode when that is not 0644; of a link, where it leads.
type files map[string]string

func ownersOf(t *testing.T, home string) files {
	t.Helper()
	f := files{}
	for p, e := range tree(t, home) {
		name, _ := filepath.Rel(home, p)
		top, _, _ := strings.Cut(name, "/")
		switch mode := e.info.Mode(); {
		case mode.IsDir() || top == ".mingos" || top == ".local":
		case mode&fs.ModeSymlink != 0:
			f[name] = "-> " + e.content
		case mode != 0o644:
			f[name] = fmt.Sprintf("%o ", mode) + e.content
		default:
			f[name] = e.content
		}
	}
	return f
}

// A start-up file is its owner's: every letter of his must survive, and he must
// be told which file changed, or what to paste when none could be. Each row is
// all the home holds beside mingos: before, after each of three installs, and
// after an uninstall from another shell; what is left out is as it was before.
func TestTheLineComesAndGoesAndTheRestStaysToTheLetter(t *testing.T) {
	const paste, L, appendOnly = "paste", pathLine, "a file macOS lets nobody write but at its end, nor replace"
	type row struct {
		name, shell          string
		have, installed, end files  // installed and end nil: as before
		hint                 string // the file named, after paste when the line is to be pasted
		more                 func(c *Config)
	}
	other := func(c *Config) { write(t, filepath.Join(filepath.Dir(c.command()), "agy"), "#!/bin/sh\n") }
	rows := []row{
		{"no file but bash's", "zsh", files{".bashrc": "a\n", ".profile": "b\n"}, files{".bashrc": "a\n", ".profile": "b\n", ".zshrc": L}, files{".bashrc": "a\n", ".profile": "b\n", ".zshrc": ""}, ".zshrc", nil},
		{"ZDOTDIR the home itself", "zsh", files{".zshrc": "a\n"}, files{".zshrc": "a\n" + L}, nil, ".zshrc", func(c *Config) { c.ZDotDir = c.Places.Home }},
		{"no newline at its end", "zsh", files{".zshrc": "a\nb"}, files{".zshrc": "a\nb\n" + L}, files{".zshrc": "a\nb\n"}, ".zshrc", nil},
		{"CRLF", "zsh", files{".zshrc": "a\r\nb\r\n"}, files{".zshrc": "a\r\nb\r\n" + L}, nil, ".zshrc", nil},
		{"the line in its middle", "zsh", files{".zshrc": "a\n" + L + "b\n"}, nil, files{".zshrc": "a\nb\n"}, ".zshrc", nil},
		{"the line changed by its owner", "zsh", files{".zshrc": "# " + L}, files{".zshrc": "# " + L + L}, nil, ".zshrc", nil},
		{"a link to a file of mode 0664", "zsh", files{".zshrc": "-> dot/zshrc", "dot/zshrc": "664 a\n"},
			files{".zshrc": "-> dot/zshrc", "dot/zshrc": "664 a\n" + L}, nil, ".zshrc", nil},
		{"another program's command beside it", "zsh", files{".zshrc": "a\n"}, files{".zshrc": "a\n" + L}, files{".zshrc": "a\n" + L}, ".zshrc", other},
		{"on PATH already, spelled another way", "zsh", files{".zshrc": "a\n"}, nil, nil, "", func(c *Config) { c.PathList = "/bin:" + filepath.Dir(c.command()) + "/" }},
		{"read-only", "zsh", files{".zshrc": "444 a\n"}, nil, nil, paste + ".zshrc", nil},
		{"a link into a directory that is not there", "zsh", files{".zshrc": "-> gone/zshrc"}, nil, nil, paste + ".zshrc", nil},
		{"a shell mingos does not know", "fish", files{".zshrc": "a\n"}, nil, nil, paste, nil},
		{"ZDOTDIR elsewhere", "zsh", files{".zshrc": "a\n"}, nil, nil, paste, func(c *Config) { c.ZDotDir = c.Places.Home + "/zsh" }},
	}
	if runtime.GOOS == "darwin" { // its terminals start login shells
		rows = append(rows,
			row{"bash, .bash_profile before all", "bash", files{".bash_profile": "a\n", ".bash_login": "b\n", ".profile": "c\n"}, files{".bash_profile": "a\n" + L, ".bash_login": "b\n", ".profile": "c\n"}, nil, ".bash_profile", nil},
			row{"bash, .bash_login before .profile", "bash", files{".bash_login": "b\n", ".profile": "c\n"}, files{".bash_login": "b\n" + L, ".profile": "c\n"}, nil, ".bash_login", nil},
			row{"bash, .profile", "bash", files{".profile": "c\n"}, files{".profile": "c\n" + L}, nil, ".profile", nil},
			row{appendOnly, "zsh", files{".zshrc": "a\n"}, files{".zshrc": "a\n" + L}, files{".zshrc": "a\n" + L}, ".zshrc", nil},
			row{"bash, .bashrc alone", "bash", files{".bashrc": "a\n"}, files{".bashrc": "a\n", ".bash_profile": L}, files{".bashrc": "a\n", ".bash_profile": ""}, ".bash_profile", nil})
	} else {
		rows = append(rows, row{"bash", "bash", files{".bashrc": "a\n", ".profile": "a\n"}, files{".bashrc": "a\n" + L, ".profile": "a\n"}, nil, ".bashrc", nil})
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			c := configOf(t, t.TempDir())
			c.Shell = "/usr/bin/" + r.shell
			for name, content := range r.have {
				p, mode := filepath.Join(c.Places.Home, name), fs.FileMode(0o644)
				if target, link := strings.CutPrefix(content, "-> "); link {
					if err := os.Symlink(target, p); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if n, _ := fmt.Sscanf(content, "%o ", &mode); n == 1 {
					content = content[4:]
				}
				write(t, p, content)
				if err := os.Chmod(p, mode); err != nil {
					t.Fatal(err)
				}
			}
			if r.more != nil {
				r.more(&c)
			}
			if r.name == appendOnly {
				flag := func(f string) { _ = exec.Command("/usr/bin/chflags", f, filepath.Join(c.Places.Home, ".zshrc")).Run() }
				flag("uappnd")
				t.Cleanup(func() { flag("nouappnd") })
			}
			holds := func(when string, want files) {
				t.Helper()
				if want == nil {
					want = r.have
				}
				if got := ownersOf(t, c.Places.Home); !maps.Equal(got, want) {
					t.Errorf("after the %s the home holds %q; want %q", when, got, want)
				}
			}
			for i, want := range []Outcome{Installed, AlreadyInstalled, AlreadyInstalled} {
				if i == 2 && r.installed[r.hint] == L {
					_ = os.Remove(filepath.Join(c.Places.Home, r.hint))
				}
				got, err := Install(c.of("A"), releaseOf("A"))
				if err != nil || got.Outcome != want {
					t.Fatalf("install: %q, %v; want %q", got.Outcome, err, want)
				}
				holds("install", r.installed)
				file, toPaste := strings.CutPrefix(r.hint, paste)
				if strings.Contains(got.PathHint, strings.TrimSpace(L)) != toPaste || (got.PathHint == "") != (r.hint == "") ||
					file != "" && !strings.Contains(got.PathHint, "/"+file) || toPaste && strings.HasPrefix(strings.ToLower(got.PathHint), "added") {
					t.Errorf("the install's path_hint is %q; want %q", got.PathHint, r.hint)
				}
				// Said again of a line that is there, "open a new window" helps nobody
				// whose shell reads another file.
				if there := i > 0 && file != "" && !toPaste && got.PathHint != ""; there && r.installed[r.hint] != L && !strings.Contains(got.PathHint, "another start-up file") {
					t.Errorf("the line was there before: %q does not say what if a new window does not find mingos", got.PathHint)
				}
			}
			c.Shell = "/usr/bin/fish"
			got, err := Uninstall(c)
			if err != nil || got.Outcome != Uninstalled {
				t.Errorf("uninstall: %q, %v; want %q", got.Outcome, err, Uninstalled)
			}
			holds("uninstall", r.end)
			if stays := strings.Contains(r.end[".zshrc"], L); strings.Contains(got.PathHint, "/.zshrc") != stays || !stays && got.PathHint != "" {
				t.Errorf("the uninstall's path_hint is %q; the line stays: %v", got.PathHint, stays)
			}
		})
	}
}
