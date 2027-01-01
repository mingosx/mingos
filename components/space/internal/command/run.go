package command

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
	"github.com/mingosx/mingos/shared/jsonl"
)

type Input struct {
	spacecontract.Context
	Base   basedir.Env
	CwdErr error
	NewID  func() string
}

var (
	codes      = append(spacecontract.Codes, cli.CodeBaseDirUnknown, cli.CodeIOFailed, gittool.Unavailable)
	unsafePath = codes.Add("unsafe_path", "this location cannot be used for a space", "choose a directory outside another space, Desktop, Downloads, Documents and OneDrive, never the home itself")
	notEmpty   = codes.Add("not_empty", "the directory already has files", "ask before using mingos space add DIR, then mingos space new --path DIR")
	version    = jsonl.Version{Reader: 1, Writer: 1}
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
	var lines []string
	if r.Spaces != nil {
		for _, s := range r.Spaces {
			lines = append(lines, s.String())
		}
		return cmp.Or(strings.Join(lines, "\n"), "No spaces registered yet.")
	}
	if r.Source != "" {
		return r.Path + " (" + r.ID + ", " + r.Source + ")"
	}
	if r.Note != "" {
		lines = append(lines, r.Note)
	}
	if len(r.MissingRoles) > 0 {
		lines = append(lines, "Missing folders: "+strings.Join(r.MissingRoles, ", "))
	}
	return strings.Join(append(lines, "✓ "+r.Action+" "+r.Space.String()), "\n")
}

func (in Input) Run(o cli.Output, args []string) int {
	own, baseErr := basedir.Mingos(in.Base)
	file := filepath.Join(own, spacecontract.Name, "spaces.jsonl")
	h := cli.Help{Words: spacecontract.Words, About: "Create, register and locate spaces.", ErrorCodes: codes,
		Description: "Space marks and the local registry use format 1. Ask where to create a space and choose zh or en for this conversation. For other languages use en, then rename the folders. New spaces have no commits or history until committed. Ask before committing. Secrets can be tracked, keep that repository private. Before putting a separate repository under Projects, add its directory to the .gitignore in Projects"}
	if baseErr == nil {
		h.Places = map[string]string{"spaces": file}
	}
	var reg spacecontract.Registry
	var r result
	action := func(do func(cli.Line) error) func(cli.Line) (cli.Result, error) {
		return func(l cli.Line) (cli.Result, error) {
			if baseErr != nil {
				return nil, cli.BaseDirUnknown(baseErr)
			}
			if in.CwdErr != nil {
				return nil, cli.IOFailed("reading", ".", in.CwdErr)
			}
			var err error
			reg, err = spacecontract.List(file)
			if err != nil {
				return nil, err
			}
			r.Identity, r.Action = o.Identity, l.Word
			return &r, do(l)
		}
	}
	locate := action(func(l cli.Line) error {
		var err error
		r.Space, err = reg.Locate(in.Context, l.Values["--space"], l.Argument)
		return err
	})
	record := func(op, path string) error {
		e := spacecontract.Entry{Version: version, Action: op, ID: r.ID, Path: path}
		if err := jsonl.Append(file, e); err != nil {
			return cli.IOFailed("appending", file, err)
		}
		return nil
	}
	add := func(folders []spacecontract.Folder) error {
		r.MissingRoles = []string{}
		for _, f := range folders {
			if !f.Exists {
				r.MissingRoles = append(r.MissingRoles, f.Role)
			} else if err := mark(f.Path, f.Role, ""); err != nil {
				return err
			}
		}
		if reg.ByID(r.ID).Path == r.Path {
			return nil
		}
		return record("add", r.Path)
	}
	return o.Run(args, h, map[string]func(cli.Line) (cli.Result, error){
		"space list":    action(func(cli.Line) error { r.Spaces = reg; return nil }),
		"space current": locate,
		"space folder":  locate,
		"space remove": action(func(l cli.Line) error {
			r.ID, r.Path = l.Argument, reg.ByID(l.Argument).Path
			if r.Path == "" {
				return spacecontract.Missing.Fail(nil, "no space registered as %q", l.Argument)
			}
			return record("remove", "")
		}),
		"space add": action(func(l cli.Line) error {
			folders, err := in.plan(&r, reg, l.Argument, false)
			if err != nil {
				return err
			}
			return add(folders)
		}),
		"space new": action(func(l cli.Line) error {
			lang := cmp.Or(l.Values["--language"], "en")
			if lang != "zh" && lang != "en" {
				return cli.WrongLine("mingos space new", "--language needs zh or en")
			}
			dir := cmp.Or(l.Values["--path"], filepath.Join(filepath.Dir(own), contract.Name))
			folders, err := in.plan(&r, reg, dir, lang == "zh")
			if err != nil {
				return err
			}
			if err := fill(folders); err != nil {
				return err
			}
			return add(folders)
		}),
	})
}

func (in Input) plan(r *result, reg spacecontract.Registry, dir string, chinese bool) ([]spacecontract.Folder, error) {
	creating := r.Action == "space new"
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(in.Cwd, dir)
	}
	root, err := in.MainTree(dir)
	if err != nil {
		return nil, err
	}
	root, protected, err := basedir.Check(in.Base, root)
	if err != nil {
		return nil, cli.IOFailed("resolving", dir, err)
	}
	if !utf8.ValidString(root) {
		return nil, cli.WrongLine("mingos space", "path is not UTF-8")
	}
	if root == "" || protected && creating {
		return nil, unsafePath.Fail(nil, "cannot use %s for this space", dir)
	}
	if protected {
		r.Note = "warning: this location can require system permission or cloud access"
	}
	outer, err := in.Enclosing(filepath.Dir(root))
	if err != nil {
		return nil, err
	}
	role, id, err := spacecontract.ReadMark(root)
	if err != nil {
		return nil, err
	}
	if outer.ID != "" || role != "" && role != spacecontract.Name {
		return nil, unsafePath.Fail(nil, "%s is inside another space", root)
	}
	r.ID, r.Path = id, root
	if err := reg.CheckCopy(r.Space); err != nil {
		return nil, err
	}
	if creating {
		if err := in.init(r); err != nil {
			return nil, err
		}
	}
	if id == "" {
		r.ID = in.NewID()
		if err := mark(root, spacecontract.Name, r.ID); err != nil {
			return nil, err
		}
	}
	return spacecontract.Folders(root, chinese)
}

func (in Input) init(r *result) error {
	entries, err := os.ReadDir(r.Path)
	if err != nil && !os.IsNotExist(err) {
		return cli.IOFailed("reading", r.Path, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if r.ID == "" && len(names) > 0 {
		return notEmpty.Fail(names, "%s contains %s", r.Path, strings.Join(names, ", "))
	}
	if !slices.Contains(names, ".git") {
		if _, err := in.Git(in.Cwd, "init", "-q", "--", r.Path); err != nil {
			return err
		}
		if _, err := in.Git(r.Path, "config", "--local", "core.longpaths", "true"); err != nil {
			return err
		}
		r.Note = "No commits yet. There is no history until the first commit. Ask before committing."
	}
	return create(filepath.Join(r.Path, ".gitattributes"), []byte("* text=auto eol=lf\n"), true)
}

func fill(folders []spacecontract.Folder) error {
	for i, f := range folders {
		if !f.Exists {
			if err := os.Mkdir(f.Path, 0755); err != nil {
				return cli.IOFailed("creating", f.Path, err)
			}
			folders[i].Exists = true
		}
		if f.Role != "references" {
			continue
		}
		entries, err := os.ReadDir(f.Path)
		if err != nil {
			return cli.IOFailed("reading", f.Path, err)
		}
		if len(entries) == 0 {
			rules := "*\n!/.gitignore\n!/" + basedir.MarkDir + "/\n!/" + basedir.MarkDir + "/identity.json\n"
			if err := create(filepath.Join(f.Path, ".gitignore"), []byte(rules), true); err != nil {
				return err
			}
		}
	}
	return nil
}

func create(path string, data []byte, keep bool) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if keep && os.IsExist(err) {
		return nil
	}
	if err == nil {
		_, err = f.Write(data)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		return cli.IOFailed("creating", path, err)
	}
	return nil
}

func mark(root, role, id string) error {
	dir := filepath.Join(root, basedir.MarkDir)
	err := os.Mkdir(dir, 0755)
	if err == nil {
		err = basedir.Hide(dir)
	} else if os.IsExist(err) {
		info, e := os.Lstat(dir)
		if e == nil && info.IsDir() {
			err = nil
		}
	}
	if err != nil {
		return cli.IOFailed("creating", dir, err)
	}
	data, err := json.Marshal(spacecontract.Mark{Version: version, Role: role, ID: id})
	if err != nil {
		return cli.IOFailed("encoding", dir, err)
	}
	return create(filepath.Join(dir, "identity.json"), append(data, '\n'), false)
}
