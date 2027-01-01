package contract

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
)

// Context carries the caller's directory and Git environment.
type Context struct {
	Cwd, PathList string
	Env           []string
}

func (c Context) Git(dir string, args ...string) (string, error) {
	git, err := gittool.Find(c.PathList, c.Env)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, git, append([]string{"-C", dir}, args...)...)
	cmd.Env = slices.DeleteFunc(slices.Clone(c.Env), func(pair string) bool {
		name, _, _ := strings.Cut(pair, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
			return true
		}
		return false
	})
	out, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			err = fmt.Errorf("%w: %s", err, e.Stderr)
		}
		return "", cli.IOFailed("running git in", dir, err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func (c Context) MainTree(dir string) (string, error) {
	file := filepath.Join(dir, ".git")
	info, err := os.Lstat(file)
	if os.IsNotExist(err) || err == nil && !info.Mode().IsRegular() {
		return dir, nil
	}
	if err != nil {
		return "", cli.IOFailed("checking", file, err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", cli.IOFailed("reading", file, err)
	}
	if !strings.HasPrefix(string(data), "gitdir: ") {
		return dir, nil
	}
	common, err := c.Git(dir, "rev-parse", "--git-common-dir")
	if err != nil || filepath.Base(common) != ".git" {
		return dir, err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	return filepath.Dir(common), nil
}

type Space struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Missing bool   `json:"missing,omitempty"`
	Source  string `json:"source,omitempty"`
}

func (r Registry) List() ([]Space, error) {
	list := []Space{}
	for _, id := range slices.Sorted(maps.Keys(r)) {
		_, actual, err := ReadMark(r[id])
		if err != nil {
			return nil, err
		}
		list = append(list, Space{ID: id, Path: r[id], Missing: id != actual})
	}
	return list, nil
}

func (r Registry) CheckCopy(s Space) error {
	if old := r[s.ID]; old != "" && old != s.Path {
		_, id, err := ReadMark(old)
		if err != nil {
			return err
		}
		if id == s.ID {
			a, _ := os.Stat(old)
			b, _ := os.Stat(s.Path)
			if !os.SameFile(a, b) {
				return Duplicate.Fail([]string{old, s.Path}, "space %s is at both %s and %s", id, old, s.Path)
			}
		}
	}
	return nil
}

func (c Context) Enclosing(dir string) (Space, error) {
	for ; ; dir = filepath.Dir(dir) {
		root, err := c.MainTree(dir)
		if err != nil {
			return Space{}, err
		}
		_, id, err := ReadMark(root)
		if err != nil || id != "" || dir == filepath.Dir(dir) {
			return Space{ID: id, Path: root, Source: "current"}, err
		}
	}
}

// Locate returns the root or a role's folder. An explicit ID always wins.
func (r Registry) Locate(c Context, id, role string) (s Space, err error) {
	if role != "" && !slices.Contains(Roles(), role) {
		return s, cli.WrongLine("mingos space folder", "unknown role %q", role)
	}
	if id == "" {
		s, err = c.Enclosing(c.Cwd)
		if err != nil {
			return s, err
		}
		if s.ID != "" {
			err = r.CheckCopy(s)
		}
	}
	if s.ID == "" {
		s.Source = "explicit"
		if id == "" {
			switch len(r) {
			case 0:
				return s, none.Fail(nil, "no space found")
			case 1:
				id, s.Source = slices.Sorted(maps.Keys(r))[0], "only"
			default:
				list, err := r.List()
				if err != nil {
					return s, err
				}
				e := multiple.Fail(list, "choose a space: %v", list)
				if role != "" {
					e.Hint = "run mingos space folder " + role + " --space ID"
				}
				return s, e
			}
		}
		s.ID, s.Path = id, r[id]
		var actual string
		if s.Path != "" {
			_, actual, err = ReadMark(s.Path)
		}
		if err == nil && actual != id {
			err = Missing.Fail(s, "cannot find space %s at %s", id, s.Path)
		}
	}
	if err != nil || role == "" {
		return s, err
	}
	folders, _, err := Folders(s.Path, "")
	if err != nil {
		return s, err
	}
	for _, f := range folders {
		if f.Role == role && f.Exists {
			s.Path = f.Path
			return s, nil
		}
	}
	return s, absent.Fail(s, "no %s folder in %s", role, s.Path)
}
