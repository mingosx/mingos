package command

import (
	"cmp"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/jsonl"
	"github.com/mingosx/mingos/shared/settings"
)

type Input struct {
	spacecontract.Context
	Base basedir.Env
	Args []string
}

var (
	version = jsonl.Version{Reader: 1, Writer: 1} // identity files and removals
	adding  = jsonl.Version{Reader: 1, Writer: 2} // registrations: writer 1 knows no folder_id
)

type result struct {
	cli.Identity
	spacecontract.Space
	Action       string                 `json:"action"`
	Note         string                 `json:"note,omitempty"`
	MissingRoles []string               `json:"missing_roles,omitzero"`
	Spaces       spacecontract.Registry `json:"spaces,omitzero"`
}

func (r result) Human() string {
	if r.Spaces != nil {
		var lines []string
		for _, s := range r.Spaces {
			lines = append(lines, s.String())
		}
		return cmp.Or(strings.Join(lines, "\n"), "No spaces registered yet.")
	}
	if r.Source != "" {
		return r.Path + " (" + r.ID + ", " + r.Source + ")"
	}
	note := r.Note
	if len(r.MissingRoles) > 0 {
		note += "\nMissing folders: " + strings.Join(r.MissingRoles, ", ")
	}
	return strings.TrimLeft(note+"\n✓ "+r.Action+" "+r.Space.String(), "\n")
}

func Run(o cli.Output, in Input) int {
	own, _ := basedir.Mingos(in.Base) // List reports a missing home only when running an action.
	locate := func(l cli.Line) (cli.Result, error) {
		s, err := spacecontract.Locate(in.Base, in.Context, l.Values["--space"], l.Argument)
		return result{Identity: o.Identity, Action: l.Word, Space: s}, err
	}
	action := func(l cli.Line) (cli.Result, error) {
		r := result{Identity: o.Identity, Action: l.Word}
		all, err := spacecontract.All(in.Base, in.Context)
		if err == nil && l.Word != "space list" {
			return &r, in.update(&r, all, own, l)
		}
		r.Spaces = all.Enabled()
		return r, err
	}
	return o.Run(in.Args, help(own), map[string]func(cli.Line) (cli.Result, error){
		"space current": locate, "space folder": locate,
		"space list": action, "space remove": action,
		"space add": action, "space new": action,
	})
}

func (in Input) update(r *result, all spacecontract.Registry, own string, l cli.Line) error {
	file, reg := spacecontract.RegistryFile(own), all.Enabled()
	if l.Word == "space remove" {
		r.ID, r.Path = l.Argument, reg.ByID(l.Argument).Path
		if r.Path == "" {
			return spacecontract.Missing.Fail(nil, "no space registered as %q", l.Argument)
		}
		return jsonl.Append(file, spacecontract.Entry{Version: version, Action: "remove", ID: r.ID})
	}
	dir, lang := l.Argument, l.Values["--language"]
	if l.Word == "space new" {
		if lang != "" && lang != "zh" && lang != "en" {
			return cli.WrongLine("mingos space new", "--language needs zh or en")
		}
		if lang == "" {
			set, err := settings.Read(own)
			if err != nil {
				return err
			}
			lang = set.Lang(in.Env)
		}
		dir = cmp.Or(l.Values["--path"], filepath.Join(filepath.Dir(own), contract.Name))
	}
	folders, err := in.plan(r, reg, dir, lang == "zh")
	if err == nil && l.Word == "space new" {
		err = fill(folders)
	}
	if err != nil {
		return err
	}
	// A space on file, removed from the list or not, is only taken into the list
	// again: adding it writes nothing into it.
	onFile := l.Word == "space add" && all.ByID(r.ID).Record.ID != ""
	r.MissingRoles = []string{}
	for _, f := range folders {
		switch {
		case !f.Exists:
			r.MissingRoles = append(r.MissingRoles, f.Role)
		case !onFile:
			if err := mark(f.Path, f.Role, ""); err != nil {
				return err
			}
		}
	}
	folderID := basedir.FolderID(r.Path)
	// Against what is on file, not where the space was found: registering it
	// where it was moved to must write.
	if old := reg.ByID(r.ID).Record; old.Path == r.Path && old.FolderID == folderID {
		return nil
	}
	return jsonl.Append(file, spacecontract.Entry{Version: adding, Action: "add", ID: r.ID, Path: r.Path, FolderID: folderID})
}

func (in Input) plan(r *result, reg spacecontract.Registry, dir string, chinese bool) ([]spacecontract.Folder, error) {
	creating := r.Action == "space new"
	if !filepath.IsAbs(dir) {
		if in.CwdErr != nil {
			return nil, cli.IOFailed("reading", ".", in.CwdErr)
		}
		dir = in.Cwd + string(filepath.Separator) + dir
	}
	root, hasGit, err := in.MainTree(dir)
	if err != nil {
		return nil, err
	}
	canAdd, canCreate, err := basedir.Check(in.Base, root)
	if err != nil {
		return nil, cli.IOFailed("resolving", dir, err)
	}
	if !utf8.ValidString(root) {
		return nil, cli.WrongLine("mingos space", "path is not UTF-8")
	}
	if !canAdd || !canCreate && creating {
		return nil, spacecontract.UnsafePath.Fail(nil, "cannot use %s for this space", dir)
	}
	if !canCreate {
		r.Note = "warning: this location can require system permission or cloud access"
	}
	role, id, err := spacecontract.ReadMark(root)
	if err != nil {
		return nil, err
	}
	if outer, err := in.Enclosing(filepath.Dir(root)); err != nil {
		return nil, err
	} else if outer.ID != "" || role != "" && role != spacecontract.Name {
		return nil, spacecontract.UnsafePath.Fail(nil, "%s is inside another space", root)
	}
	r.ID, r.Path = id, root
	if err := reg.CheckCopy(r.Space); err != nil {
		return nil, err
	}
	folders, err := spacecontract.Folders(root, chinese)
	if err == nil && creating {
		err = in.init(r, hasGit)
	}
	if err == nil && id == "" {
		r.ID = rand.Text()
		err = mark(root, spacecontract.Name, r.ID)
	}
	return folders, err
}

func (in Input) init(r *result, hasGit bool) error {
	entries, err := os.ReadDir(r.Path)
	if err != nil && !os.IsNotExist(err) {
		return cli.IOFailed("reading", r.Path, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if r.ID == "" && len(names) > 0 {
		return spacecontract.NotEmpty.Fail(names, "%s contains %s", r.Path, strings.Join(names, ", "))
	}
	if !hasGit {
		if _, err := in.Git(filepath.VolumeName(r.Path)+string(filepath.Separator), "init", "-q", "--", r.Path); err != nil {
			return err
		}
		if _, err := in.Git(r.Path, "config", "--local", "core.longpaths", "true"); err != nil {
			return err
		}
		r.Note = "No commits yet. There is no history until the first commit. Ask before committing."
	}
	return create(r.Path, ".gitattributes", []byte("* text=auto eol=lf\n"), true)
}

func fill(folders []spacecontract.Folder) error {
	for i, f := range folders {
		if !f.Exists {
			if err := os.Mkdir(f.Path, 0755); err != nil {
				return cli.IOFailed("creating", f.Path, err)
			}
			folders[i].Exists = true
		}
		if f.Role == "references" && f.Empty {
			rules := "*\n!/.gitignore\n!/" + basedir.MarkDir + "/\n!/" + basedir.MarkDir + "/identity.json\n"
			if err := create(f.Path, ".gitignore", []byte(rules), true); err != nil {
				return err
			}
		}
	}
	return nil
}

func create(dir, name string, data []byte, keep bool) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return cli.IOFailed("opening", dir, err)
	}
	defer root.Close()
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if keep && os.IsExist(err) {
		return nil
	}
	if err == nil {
		_, err = f.Write(data)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		return cli.IOFailed("creating", filepath.Join(dir, name), err)
	}
	return nil
}

func mark(root, role, id string) error {
	dir := filepath.Join(root, basedir.MarkDir)
	err := os.Mkdir(dir, 0755)
	if err == nil {
		err = basedir.Hide(dir)
	}
	if err != nil && !os.IsExist(err) {
		return cli.IOFailed("creating", dir, err)
	}
	data, _ := json.Marshal(spacecontract.Mark{Version: version, Role: role, ID: id})
	return create(root, filepath.Join(basedir.MarkDir, "identity.json"), append(data, '\n'), false)
}
