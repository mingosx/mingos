package command

import (
	"slices"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/cli"
)

var (
	codes      = slices.Clone(spacecontract.Codes)
	unsafePath = codes.Add("unsafe_path", "this location cannot be used for a space", "choose a directory outside another space, Desktop, Downloads, Documents and OneDrive, never the home itself")
	notEmpty   = codes.Add("not_empty", "the directory already has files", "ask before using mingos space add DIR, then mingos space new --path DIR")
)

func help(own string) cli.Help {
	h := cli.Help{Words: spacecontract.Words, About: "Create, register and locate spaces.", ErrorCodes: codes,
		Description: "Space marks use format 1; registrations in the local registry have writer version 2. Ask where to create a space. New folder names follow the system language: leave --language out unless the user names a language, and when filling in the missing folders of an existing space, pass the language its folders are in. For other languages use en, then rename the folders. New spaces have no commits or history until committed. Ask before committing. Secrets can be tracked, keep that repository private. Before putting a separate repository under Projects, add its directory to the .gitignore in Projects"}
	if own != "" {
		h.Places = map[string]string{"spaces": spacecontract.RegistryFile(own)}
	}
	return h
}
