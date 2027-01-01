package contract

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

var folderNames = []struct{ parent, en, zh string }{
	{Name, "Secrets", "保险箱"}, {Name, "Playbooks", "武器库"},
	{Name, "Projects", "工作区"}, {Name, "References", "案例库"},
	{Name, "Materials", "资料箱"},
	{"materials", "Reminders", "待办"}, {"materials", "Memories", "记忆"},
	{"materials", "Issues", "议题"}, {"materials", "Notes", "笔记"},
	{"materials", "Research", "调研"}, {"materials", "Clippings", "收藏"},
	{"materials", "Attachments", "附件"}, {"materials", "Diagrams", "图表"},
	{"materials", "Templates", "模板"},
}

func Roles() []string {
	roles := make([]string, len(folderNames))
	for i, names := range folderNames {
		roles[i] = strings.ToLower(names.en)
	}
	return roles
}

type Folder struct {
	Role, Path     string
	Marked, Exists bool
}

func duplicateFolder(role, a, b string) error {
	return DuplicateFolder.Fail(map[string]any{"role": role, "paths": []string{a, b}}, "two folders for %s: %s and %s", role, a, b)
}

const searchDepth = 3

func scan(parent string, level int, marked map[string]Folder, plain map[string]bool) error {
	entries, err := os.ReadDir(parent)
	if err != nil && (level != 0 || !os.IsNotExist(err)) {
		return cli.IOFailed("reading", parent, err)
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
			plain[dir] = true
		case marked[role].Marked:
			return duplicateFolder(role, marked[role].Path, dir)
		default:
			marked[role] = Folder{role, dir, true, true}
		}
		if level+1 < searchDepth {
			if err := scan(dir, level+1, marked, plain); err != nil {
				return err
			}
		}
	}
	return nil
}

// Folders prefers marks anywhere within three levels. Names count only under
// the right parent. Only new sets language and will create the missing folders.
func Folders(root, language string) (found []Folder, unknown []string, err error) {
	folders, plain := map[string]Folder{Name: {Path: root, Exists: true}}, map[string]bool{}
	if err := scan(root, 0, folders, plain); err != nil {
		return nil, nil, err
	}
	for i, role := range Roles() {
		names, f := folderNames[i], folders[role]
		if !f.Marked {
			parent := folders[names.parent]
			en, zh := filepath.Join(parent.Path, names.en), filepath.Join(parent.Path, names.zh)
			if parent.Exists && plain[en] && plain[zh] {
				return nil, nil, duplicateFolder(role, en, zh)
			}
			exists := parent.Exists && (plain[en] || plain[zh])
			dir := en
			if (exists && plain[zh]) || (!exists && language == "zh") {
				dir = zh
			}
			if exists {
				delete(plain, dir)
			} else if language != "" && strings.Count(strings.TrimPrefix(dir, root), string(filepath.Separator)) > searchDepth {
				return nil, nil, cli.IOFailed("creating", dir, errors.New("outside the three levels searched"))
			}
			f = Folder{role, dir, false, exists}
			folders[role] = f
		}
		found = append(found, f)
	}
	return found, slices.Sorted(maps.Keys(plain)), nil
}
