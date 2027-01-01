package command

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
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
	Config string
	CwdErr error
	NewID  func() string
}

var (
	codes      = append(spacecontract.Codes, cli.CodeBaseDirUnknown, cli.CodeIOFailed, gittool.Unavailable)
	unsafePath = codes.Add("unsafe_path", "this location cannot be used for a space", "choose a directory outside another space, program directories, Desktop, Downloads and Documents, never the home itself")
	notEmpty   = codes.Add("not_empty", "the directory already has files", "ask before using mingos space add DIR, then mingos space new --path DIR")
)

type result struct {
	cli.Identity
	spacecontract.Space
	Action  string                 `json:"action"`
	Note    string                 `json:"note,omitempty"`
	Unknown []string               `json:"unknown,omitempty"`
	Spaces  *[]spacecontract.Space `json:"spaces,omitempty"`
}

func (r result) Human() string {
	var lines []string
	if r.Spaces != nil {
		for _, s := range *r.Spaces {
			line := s.ID + "  " + s.Path
			if s.Missing {
				line += " (missing)"
			}
			lines = append(lines, line)
		}
		return cmp.Or(strings.Join(lines, "\n"), "No spaces registered yet.")
	}
	if r.Source != "" {
		return r.Path + " (" + r.ID + ", " + r.Source + ")"
	}
	if r.Note != "" {
		lines = append(lines, r.Note)
	}
	for _, p := range r.Unknown {
		lines = append(lines, "Unrecognized directory: "+p)
	}
	return strings.Join(append(lines, "✓ "+r.Action+" "+r.ID+" "+r.Path), "\n")
}

func (in Input) Run(o cli.Output, args []string) int {
	own, baseErr := basedir.Mingos(in.Base)
	file := filepath.Join(own, spacecontract.Name, "spaces.jsonl")
	h := cli.Help{Words: spacecontract.Words, About: "Create, register and locate spaces.", ErrorCodes: codes, Description: "Space marks and the local registry use format 1. Ask where to create a space and choose zh or en for this conversation. For other languages use en, then rename the folders. New spaces have no commits or history until committed. Ask before committing. Secrets can be tracked, keep that repository private. Before putting a separate repository under Projects, add its directory to the .gitignore in Projects"}
	if baseErr == nil {
		h.Places = map[string]string{"spaces": file}
	}
	run := func(l cli.Line) (cli.Result, error) {
		if baseErr != nil {
			return nil, cli.BaseDirUnknown(baseErr)
		}
		if in.CwdErr != nil {
			return nil, cli.IOFailed("reading", ".", in.CwdErr)
		}
		reg, err := spacecontract.Read(file)
		if err != nil {
			return nil, err
		}
		r := result{Identity: o.Identity, Action: l.Word}
		entry := spacecontract.Entry{Version: version}
		switch l.Word {
		case "space list":
			list, err := reg.List()
			r.Spaces = &list
			return r, err
		case "space current", "space folder":
			r.Space, err = reg.Locate(in.Context, l.Values["--space"], l.Argument)
			return r, err
		case "space remove":
			r.ID, r.Path = l.Argument, reg[l.Argument]
			if r.Path == "" {
				return nil, spacecontract.Missing.Fail(nil, "no space registered as %q", l.Argument)
			}
			entry.Action, entry.ID = "remove", r.ID
		default:
			lang, dir := "", l.Argument
			if l.Word == "space new" {
				lang = cmp.Or(l.Values["--language"], "en")
				if lang != "zh" && lang != "en" {
					return nil, cli.WrongLine("mingos space new", "--language needs zh or en")
				}
				dir = cmp.Or(l.Values["--path"], filepath.Join(filepath.Dir(own), contract.Name))
			}
			if err := in.register(&r, reg, dir, lang); err != nil {
				return nil, err
			}
			if reg[r.ID] == r.Path {
				return r, nil
			}
			entry.Action, entry.ID, entry.Path = "add", r.ID, r.Path
		}
		if err := jsonl.Append(file, entry); err != nil {
			return nil, cli.IOFailed("appending", file, err)
		}
		return r, nil
	}
	return o.Run(args, h, map[string]func(cli.Line) (cli.Result, error){"space list": run, "space current": run, "space folder": run, "space remove": run, "space new": run, "space add": run})
}

func (in Input) register(r *result, reg spacecontract.Registry, dir, language string) error {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(in.Cwd, dir)
	}
	root, err := in.MainTree(dir)
	if err != nil {
		return err
	}
	root, protected, err := basedir.Check(in.Base, in.Config, root)
	if err != nil {
		return cli.IOFailed("resolving", dir, err)
	}
	if !utf8.ValidString(root) {
		return cli.WrongLine("mingos space", "path is not UTF-8")
	}
	if root == "" || protected && language != "" {
		return unsafePath.Fail(nil, "cannot use %s for this space", dir)
	}
	if protected {
		r.Note = "warning: this location can require system permission to access"
	}
	outer, err := in.Enclosing(filepath.Dir(root))
	if err != nil {
		return err
	}
	role, id, err := spacecontract.ReadMark(root)
	if err != nil {
		return err
	}
	if outer.ID != "" || role != "" && role != spacecontract.Name {
		return unsafePath.Fail(nil, "%s is inside another space", root)
	}
	r.ID, r.Path = id, root
	if err := reg.CheckCopy(r.Space); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil && !(os.IsNotExist(err) && language != "") {
		return cli.IOFailed("reading", root, err)
	}
	if language != "" && id == "" && len(entries) > 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return notEmpty.Fail(names, "%s contains %s", root, strings.Join(names, ", "))
	}
	folders, unknown, err := spacecontract.Folders(root, language)
	if err != nil {
		return err
	}
	r.Unknown = unknown
	if language != "" {
		if _, err := os.Lstat(filepath.Join(root, ".git")); os.IsNotExist(err) {
			if _, err := in.Git(in.Cwd, "init", "-q", "--", root); err != nil {
				return err
			}
			if runtime.GOOS == "windows" {
				if _, err := in.Git(root, "config", "--local", "core.longpaths", "true"); err != nil {
					return err
				}
			}
			r.Note = "No commits yet. There is no history until the first commit. Ask before committing."
		} else if err != nil {
			return cli.IOFailed("checking", root, err)
		}
		if err := create(filepath.Join(root, ".gitattributes"), []byte("* text=auto eol=lf\n"), true); err != nil {
			return err
		}
	}
	if id == "" {
		r.ID = in.NewID()
		if err := mark(root, spacecontract.Name, r.ID); err != nil {
			return err
		}
	}
	for _, f := range folders {
		if !f.Exists {
			if language == "" {
				continue
			}
			if err := os.Mkdir(f.Path, 0755); err != nil {
				return cli.IOFailed("creating", f.Path, err)
			}
		}
		if f.Role == "references" && language != "" {
			if err := ignore(f.Path); err != nil {
				return err
			}
		}
		if !f.Marked {
			if err := mark(f.Path, f.Role, ""); err != nil {
				return err
			}
		}
	}
	return nil
}
