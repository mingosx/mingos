// Package contract describes spaces and locates one without changing it.
package contract

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/jsonl"
)

const Name = "space"

var Words = []cli.Word{{Name: Name, Description: "create, register and locate spaces", Actions: []cli.Word{
	{Name: "new", Description: "create or fill in a space", Options: []cli.Option{
		{Name: "--path", Value: "DIR", Optional: true, Description: "defaults to mingos in your home"},
		{Name: "--language", Value: "zh|en", Optional: true, Description: "names of new folders only, default en"},
	}},
	{Name: "add", Argument: "DIR", Description: "register a directory without filling it in"},
	{Name: "list", Description: "list registered spaces including missing ones"},
	{Name: "remove", Argument: "ID", Description: "forget a space on this machine, leaving its files alone"},
	{Name: "current", Description: "locate the enclosing space or the sole registered space"},
	{Name: "folder", Argument: "ROLE", Description: "locate a folder by role: " + strings.Join(Roles(), ", "), Options: []cli.Option{
		{Name: "--space", Value: "ID", Optional: true, Description: "use this registered space instead of the current one"},
	}},
}}}

var (
	Codes           cli.Codes
	DuplicateFolder = Codes.Add("duplicate_folder", "two folders have the same role", "keep the role on just one folder")
	Missing         = Codes.Add("space_missing", "a space cannot be found", "check mingos space list, or run mingos space add DIR at the new location")
	Duplicate       = Codes.Add("duplicate_space", "two copies share a space ID", "to separate a copy, delete only its root "+filepath.Join(basedir.MarkDir, "identity.json")+" and run mingos space add DIR")
	multiple        = Codes.Add("multiple_spaces", "more than one space is registered", "enter the chosen space and run mingos space current")
	none            = Codes.Add("no_space", "no space here or on file", "run mingos space new or mingos space add DIR")
	absent          = Codes.Add("folder_missing", "that folder is absent", "check its name and identity, or explicitly fill in missing folders with mingos space new --path DIR")
)

type Mark struct {
	jsonl.Version
	Role string `json:"role"`
	ID   string `json:"id,omitempty"`
}

func ReadMark(dir string) (role, id string, err error) {
	p := filepath.Join(dir, basedir.MarkDir)
	for _, part := range []string{p, filepath.Join(p, "identity.json")} {
		info, err := os.Lstat(part)
		if os.IsNotExist(err) {
			return "", "", nil
		}
		if err == nil && (part == p && !info.IsDir() || part != p && !info.Mode().IsRegular()) {
			err = errors.New("expected a directory and a regular identity file")
		}
		if err != nil {
			return "", "", cli.IOFailed("checking", part, err)
		}
	}
	file := filepath.Join(p, "identity.json")
	data, err := os.ReadFile(file)
	var m Mark
	if err == nil {
		err = jsonl.Decode(data, &m)
	}
	if err == nil && ((m.Role == Name) != (m.ID != "") || m.Role != Name && !slices.Contains(Roles(), m.Role)) {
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
}

type Registry map[string]string

func Read(file string) (Registry, error) {
	r := Registry{}
	err := jsonl.Read(file, func(data []byte) error {
		var e Entry
		if err := jsonl.Decode(data, &e); err != nil {
			return err
		}
		switch {
		case e.ID != "" && e.Action == "add" && filepath.IsAbs(e.Path):
			r[e.ID] = e.Path
		case e.ID != "" && e.Action == "remove" && e.Path == "":
			delete(r, e.ID)
		default:
			return fmt.Errorf("invalid space record")
		}
		return nil
	})
	if err != nil {
		return nil, cli.IOFailed("reading", file, err)
	}
	return r, nil
}
