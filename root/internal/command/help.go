package command

import (
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/registry"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// HelpDoc is the root's only self-description: what it is, its options,
// the identity fields every output carries,
// its exit codes and error codes, the format it owns with every problem a
// manifest can have, and what the components directory holds
// right now. It reads the manifests through the same registry forwarding
// uses and starts no component.
type HelpDoc struct {
	contract.Identity
	Usage           string                 `json:"usage"`
	Description     string                 `json:"description"`
	Options         []Option               `json:"options"`
	IdentityFields  []FieldDoc             `json:"identity_fields"`
	ExitCodes       cli.Table              `json:"exit_codes"`
	ErrorCodes      []CodeInfo             `json:"error_codes"`
	Formats         []formatOut            `json:"formats"`
	Problems        []contract.ProblemInfo `json:"manifest_problems"`
	ContractVersion string                 `json:"contract_version"`
	ComponentsDir   dirDoc                 `json:"components_dir"`
	Words           []wordOut              `json:"words"`
	Broken          []brokenDoc            `json:"broken"`
	Conflicts       []conflictDoc          `json:"conflicts"`
}

type formatOut struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

type wordOut struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Component   string `json:"component"`
}

type brokenDoc struct {
	File    string           `json:"file"`
	Problem contract.Problem `json:"problem"`
	Detail  string           `json:"detail"`
}

type conflictDoc struct {
	Word       string   `json:"word"`
	Components []string `json:"components"`
}

// dirDoc is the components directory and where its path came from; Error
// is set when it could not be found or read.
type dirDoc struct {
	Path    string      `json:"path"`
	Source  string      `json:"source"`
	Ignored *ignoredDoc `json:"ignored,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type ignoredDoc struct {
	Variable string `json:"variable"`
	Reason   string `json:"reason"`
}

func dirOut(d basedir.Dir, err error) dirDoc {
	doc := dirDoc{Path: d.Path, Source: d.Source}
	if d.Ignored != "" {
		doc.Ignored = &ignoredDoc{Variable: d.Ignored, Reason: "not an absolute path; the XDG Base Directory specification says to ignore it"}
	}
	if err != nil {
		doc.Error = err.Error()
	}
	return doc
}

func brokenOut(bs []registry.Broken) []brokenDoc {
	out := []brokenDoc{}
	for _, b := range bs {
		out = append(out, brokenDoc{File: b.File, Problem: b.Problem, Detail: b.Detail})
	}
	return out
}

func help(in Input) HelpDoc {
	h := HelpDoc{
		Identity:        in.Identity,
		Usage:           Name + " [--help | --version] | " + Name + " [--] <word> [arguments...]",
		Description:     "the root: forwards <word> and its arguments, unchanged, to the component whose manifest in the components directory claims it, and exits with the component's code; it keeps no state and reaches no network",
		Options:         Options,
		IdentityFields:  IdentityFields,
		ExitCodes:       Codes,
		ErrorCodes:      CodeTable,
		Formats:         []formatOut{{Name: "manifest", Version: contract.FormatVersion}},
		Problems:        contract.Problems,
		ContractVersion: contract.Version,
		Words:           []wordOut{},
		Broken:          []brokenDoc{},
		Conflicts:       []conflictDoc{},
	}
	dir, err := contract.ComponentsDir(in.Base)
	if err != nil {
		h.ComponentsDir = dirOut(dir, err)
		return h
	}
	reg, err := registry.Load(dir.Path)
	h.ComponentsDir = dirOut(dir, err)
	if err != nil {
		return h
	}
	for _, w := range reg.Words {
		h.Words = append(h.Words, wordOut{Name: w.Name, Description: w.Description, Component: w.Component})
	}
	h.Broken = brokenOut(reg.Broken)
	for _, c := range reg.Conflicts {
		h.Conflicts = append(h.Conflicts, conflictDoc{Word: c.Word, Components: c.Components})
	}
	return h
}
