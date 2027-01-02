// Package contract describes spaces and locates one without changing it.
package contract

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
	"github.com/mingosx/mingos/shared/jsonl"
)

const Name = "space"

var Words = []cli.Word{{Name: Name, Description: "create, register and locate spaces", Actions: []cli.Word{
	{Name: "new", Description: "create or fill in a space", Options: []cli.Option{
		{Name: "--path", Value: "DIR", Optional: true, Description: "defaults to mingos in your home"},
		{Name: "--language", Value: "zh|en", Optional: true, Description: "names of new folders only; when left out the language in settings.json, else the system language"},
	}},
	{Name: "add", Argument: "DIR", Description: "register a directory without filling it in"},
	{Name: "list", Description: "list registered spaces including missing ones"},
	{Name: "remove", Argument: "ID", Description: "forget a space on this machine, leaving its files alone"},
	{Name: "current", Description: "locate the enclosing space or the sole registered space"},
	{Name: "folder", Argument: "ROLE", Description: "locate a folder by role: " + strings.Join(roles, ", "), Options: []cli.Option{
		{Name: "--space", Value: "ID", Optional: true, Description: "use this registered space instead of the current one"},
	}},
}}}

var (
	lookup   cli.Codes
	sameRole = lookup.Add("duplicate_folder", "two folders have the same role", "keep the role on just one folder")
	Missing  = lookup.Add("space_missing", "a space cannot be found", "check mingos space list, or run mingos space add DIR at the new location")
	SameID   = lookup.Add("duplicate_space", "two copies share a space ID", "to separate a copy, delete only its root "+filepath.Join(basedir.MarkDir, "identity.json")+" and run mingos space add DIR; to let the copy take over, delete that file from the other folder instead and run mingos space add DIR on the copy")
	multiple = lookup.Add("multiple_spaces", "more than one space is registered", "enter the chosen space and run mingos space current")
	none     = lookup.Add("no_space", "no space here or on file", "run mingos space new or mingos space add DIR")
	absent   = lookup.Add("folder_missing", "that folder is absent", "check its name and identity, or explicitly fill in missing folders with mingos space new --path DIR")
	Codes    = append(lookup, cli.CodeBaseDirUnknown, cli.CodeIOFailed, gittool.Unavailable)
)

// The codes with which mingos-space refuses to write at a location, for who has
// it write.
var (
	UnsafePath = cli.Code{Code: "unsafe_path", Meaning: "this location cannot be used for a space", Hint: "choose a directory outside another space, Desktop, Downloads, Documents and OneDrive, never the home itself"}
	NotEmpty   = cli.Code{Code: "not_empty", Meaning: "the directory already has files", Hint: "ask before using mingos space add DIR, then mingos space new --path DIR"}
)

type Mark struct {
	jsonl.Version
	Role string `json:"role"`
	ID   string `json:"id,omitempty"`
}

func ReadMark(dir string) (role, id string, err error) {
	file := filepath.Join(dir, basedir.MarkDir, "identity.json")
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return "", "", nil
	}
	var m Mark
	if err == nil {
		err = jsonl.Decode(data, &m)
	}
	if err == nil && ((m.Role == Name) != (m.ID != "") || m.Role != Name && !slices.Contains(roles, m.Role)) {
		err = errors.New("invalid role or space ID")
	}
	if err != nil {
		return "", "", cli.IOFailed("reading", file, err)
	}
	return m.Role, m.ID, nil
}

type Entry struct {
	jsonl.Version
	Action string `json:"action"`
	ID     string `json:"id"`
	Path   string `json:"path,omitempty"`
	// FolderID is the number basedir.FolderID gave the folder at Path, which finds
	// it once moved. Text: Windows numbers go past what JSON readers keep exact.
	FolderID string `json:"folder_id,omitempty"`
}

type Registry []Space

func RegistryFile(own string) string { return filepath.Join(own, Name, "spaces.jsonl") }

// List is every registered space, as All has them.
func List(base basedir.Env, c Context) (Registry, error) {
	all, err := All(base, c)
	return all.Enabled(), err
}

// All is every space on file, those removed from the list too and marked Off,
// in the order first registered, each where it is now (Find).
func All(base basedir.Env, c Context) (Registry, error) {
	own, err := basedir.Mingos(base)
	if err != nil {
		return nil, cli.BaseDirUnknown(err)
	}
	var ids []string
	added, off := map[string]Entry{}, map[string]bool{}
	err = jsonl.Read(RegistryFile(own), func(data []byte) error {
		var e Entry
		if err := jsonl.Decode(data, &e); err != nil {
			return err
		}
		switch {
		case e.ID != "" && e.Action == "add" && filepath.IsAbs(e.Path):
			if _, known := added[e.ID]; !known {
				ids = append(ids, e.ID)
			}
			added[e.ID], off[e.ID] = e, false
		case e.ID != "" && e.Action == "remove" && e.Path == "":
			off[e.ID] = true
		default:
			return errors.New("invalid space record")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	list := Registry{}
	for _, id := range ids {
		s := c.Find(added[id])
		s.Off = off[id]
		list = append(list, s)
	}
	return list, nil
}

// Find answers where the space registered as e is now. It writes nothing: a
// space that was renamed or moved is looked up every time.
func (c Context) Find(e Entry) Space {
	s := Space{ID: e.ID, Path: e.Path, Record: e}
	switch _, id, err := ReadMark(e.Path); {
	case err != nil:
		s.Problem = err.Error()
	case id != e.ID:
		if now := c.movedTo(e); now != "" {
			s.Path = now
		} else {
			s.Missing = true
		}
	}
	return s
}

// movedTo is where the folder registered as e is now, "" when that cannot be
// told. In a bin, inside another space or with another identity it is not the
// space any more.
func (c Context) movedTo(e Entry) string {
	near := e.Path // or the closest folder above it, to name the volume
	for near != filepath.Dir(near) {
		if _, err := os.Stat(near); err == nil {
			break
		}
		near = filepath.Dir(near)
	}
	now := basedir.FolderPath(near, e.FolderID)
	if now == "" || basedir.InTrash(now) {
		return ""
	}
	if _, id, err := ReadMark(now); err != nil || id != e.ID {
		return ""
	}
	if outer, err := c.Enclosing(filepath.Dir(now)); err != nil || outer.ID != "" {
		return ""
	}
	return now
}

// Context carries the caller's directory and Git environment.
type Context struct {
	Cwd, PathList string
	CwdErr        error
	Env           []string
}

func (c Context) Git(dir string, args ...string) (string, error) {
	c.Env = slices.DeleteFunc(slices.Clone(c.Env), func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "GIT_") })
	git, err := gittool.Find(c.PathList, c.Env)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, c.Env, 5*time.Second
	out, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			err = fmt.Errorf("%w: %s", err, e.Stderr)
		}
		return "", cli.IOFailed("running git in", dir, err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func (c Context) MainTree(path string) (string, bool, error) {
	dir, err := basedir.Physical(path)
	if err != nil {
		return "", false, cli.IOFailed("resolving", path, err)
	}
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil && !os.IsNotExist(err) {
		return "", false, cli.IOFailed("checking", dir, err)
	}
	if info != nil && info.Mode().IsRegular() {
		common, err := c.Git(dir, "rev-parse", "--git-common-dir")
		if err != nil {
			return "", false, err
		}
		if !filepath.IsAbs(common) {
			common = filepath.Join(dir, common)
		}
		if filepath.Base(common) == ".git" {
			dir = filepath.Dir(common)
		}
	}
	return dir, info != nil, nil
}

type Space struct {
	ID      string `json:"id,omitempty"`
	Path    string `json:"path,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Problem string `json:"error,omitempty"`
	Source  string `json:"source,omitempty"`
	Off     bool   `json:"-"` // removed from the list and still on file; only All has such
	Record  Entry  `json:"-"` // what the registry holds; Path is where the space is now
}

func (s Space) String() string {
	if s.Missing {
		s.Problem = "(missing)"
	}
	return strings.TrimSpace(s.ID + "  " + s.Path + " " + s.Problem)
}

// Enabled is r without the spaces removed from the list.
func (r Registry) Enabled() Registry {
	return slices.DeleteFunc(slices.Clone(r), func(s Space) bool { return s.Off })
}

func (r Registry) ByID(id string) Space {
	if i := slices.IndexFunc(r, func(s Space) bool { return s.ID == id }); i >= 0 {
		return r[i]
	}
	return Space{ID: id, Missing: true}
}

func (r Registry) CheckCopy(s Space) error {
	old := r.ByID(s.ID)
	if old.Problem != "" {
		return cli.IOFailed("reading", old.Path, errors.New(old.Problem))
	}
	if !old.Missing && old.Path != s.Path {
		a, _ := os.Stat(old.Path)
		b, _ := os.Stat(s.Path)
		if !os.SameFile(a, b) {
			return SameID.Fail([]string{old.Path, s.Path}, "space %s is at both %s and %s", s.ID, old.Path, s.Path)
		}
	}
	return nil
}

func (c Context) Enclosing(dir string) (s Space, err error) {
	for ; ; dir = filepath.Dir(dir) {
		dir, _, err = c.MainTree(dir)
		if err != nil {
			return s, err
		}
		_, id, err := ReadMark(dir)
		if err != nil || id != "" || dir == filepath.Dir(dir) {
			return Space{ID: id, Path: dir, Source: "current"}, err
		}
	}
}

func (r Registry) choose(c Context, id, role string) (Space, error) {
	if id == "" {
		if c.CwdErr != nil {
			return Space{}, cli.IOFailed("reading", ".", c.CwdErr)
		}
		s, err := c.Enclosing(c.Cwd)
		if err != nil {
			return s, err
		}
		if s.ID != "" {
			return s, r.CheckCopy(s)
		}
	}
	var s Space
	switch {
	case id != "":
		s = r.ByID(id)
		s.Source = "explicit"
	case len(r) == 0:
		return s, none.Fail(nil, "no space found")
	case len(r) == 1:
		s = r[0]
		s.Source = "only"
	default:
		e := multiple.Fail(r, "choose a space: %v", r)
		if role != "" {
			e.Hint = "run mingos space folder " + role + " --space ID"
		}
		return s, e
	}
	if s.Problem != "" {
		return s, cli.IOFailed("reading", s.Path, errors.New(s.Problem))
	}
	if s.Missing {
		return s, Missing.Fail(s, "cannot find space %s at %s", s.ID, s.Path)
	}
	return s, nil
}

// Locate returns the root or a role's folder. An explicit ID always wins.
func Locate(base basedir.Env, c Context, id, role string) (Space, error) {
	r, err := List(base, c)
	if err != nil {
		return Space{}, err
	}
	if role != "" && !slices.Contains(roles, role) {
		return Space{}, cli.WrongLine("mingos space folder", "unknown role %q", role)
	}
	s, err := r.choose(c, id, role)
	if err != nil || role == "" {
		return s, err
	}
	marked := map[string]string{}
	if err := scan(s.Path, 0, marked, map[string]bool{}); err != nil {
		return s, err
	}
	if marked[role] == "" {
		return s, absent.Fail(s, "no %s folder in %s", role, s.Path)
	}
	s.Path = marked[role]
	return s, nil
}

var folderNames = []struct{ parent, en, zh string }{
	{Name, "Secrets", "保险箱"}, {Name, "Playbooks", "武器库"}, {Name, "Projects", "工作区"},
	{Name, "References", "案例库"}, {Name, "Materials", "资料箱"},
	{"materials", "Reminders", "待办"}, {"materials", "Memories", "记忆"}, {"materials", "Issues", "议题"},
	{"materials", "Notes", "笔记"}, {"materials", "Research", "调研"}, {"materials", "Clippings", "收藏"},
	{"materials", "Attachments", "附件"}, {"materials", "Diagrams", "图表"}, {"materials", "Templates", "模板"},
}

var roles = func() []string {
	names := make([]string, len(folderNames))
	for i, n := range folderNames {
		names[i] = strings.ToLower(n.en)
	}
	return names
}()

type Folder struct {
	Role, Path    string
	Exists, Empty bool
}

func duplicateFolder(role, a, b string) error {
	return sameRole.Fail([]string{a, b}, "two folders for %s: %s and %s", role, a, b)
}

// For unmarked directories keep whether they are empty: only an empty
// References folder may receive a new ignore rule.
func scan(parent string, level int, marked map[string]string, plain map[string]bool) error {
	entries, err := os.ReadDir(parent)
	if err != nil && (level > 0 || !os.IsNotExist(err)) {
		return cli.IOFailed("reading", parent, err)
	}
	if _, ok := plain[parent]; ok {
		plain[parent] = len(entries) == 0
	}
	for _, d := range entries {
		if !d.IsDir() || d.Name() == ".git" || d.Name() == basedir.MarkDir {
			continue
		}
		dir := filepath.Join(parent, d.Name())
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return cli.IOFailed("checking", dir, err)
		}
		role, _, err := ReadMark(dir)
		if err != nil {
			return err
		}
		switch {
		case role == Name:
			continue
		case role == "":
			plain[dir] = false
		case marked[role] != "":
			return duplicateFolder(role, marked[role], dir)
		default:
			marked[role] = dir
		}
		if level < 2 {
			if err := scan(dir, level+1, marked, plain); err != nil {
				return err
			}
		}
	}
	return nil
}

// Folders names only the places where a mark is missing. Marked folders
// always win, even after moving or renaming.
func Folders(root string, chinese bool) ([]Folder, error) {
	marked, plain := map[string]string{Name: root}, map[string]bool{}
	if err := scan(root, 0, marked, plain); err != nil {
		return nil, err
	}
	var todo []Folder
	for i, n := range folderNames {
		role := roles[i]
		if marked[role] != "" {
			continue
		}
		parent := marked[n.parent]
		en, zh := filepath.Join(parent, n.en), filepath.Join(parent, n.zh)
		_, hasEN := plain[en]
		_, hasZH := plain[zh]
		if hasEN && hasZH {
			return nil, duplicateFolder(role, en, zh)
		}
		dir := en
		if hasZH || !hasEN && chinese {
			dir = zh
		}
		empty, exists := plain[dir]
		marked[role] = dir
		todo = append(todo, Folder{role, dir, exists, !exists || empty})
	}
	return todo, nil
}
