package command

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/jsonl"
)

var version = jsonl.Version{Reader: 1, Writer: 1}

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
	}
	if err != nil && !os.IsExist(err) {
		return cli.IOFailed("creating", dir, err)
	}
	data, err := json.Marshal(spacecontract.Mark{Version: version, Role: role, ID: id})
	if err != nil {
		return cli.IOFailed("encoding", dir, err)
	}
	return create(filepath.Join(dir, "identity.json"), append(data, '\n'), false)
}

func ignore(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return cli.IOFailed("reading", dir, err)
	}
	if len(entries) == 1 && entries[0].Name() == basedir.MarkDir {
		entries, err = os.ReadDir(filepath.Join(dir, basedir.MarkDir))
		if err != nil {
			return cli.IOFailed("reading", dir, err)
		}
		if len(entries) == 1 && entries[0].Name() == "identity.json" {
			entries = nil
		}
	}
	if len(entries) != 0 {
		return nil
	}
	return create(filepath.Join(dir, ".gitignore"), []byte("*\n!/.gitignore\n!/"+basedir.MarkDir+"/\n!/"+basedir.MarkDir+"/identity.json\n"), true)
}
