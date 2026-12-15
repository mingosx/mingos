package report

import (
	"os"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
)

// Machine writes JSON Lines on stdout and nothing on stderr.
type Machine struct {
	run  *cli.Lines // the run: a writing command, stops at a safe point on a broken pipe
	read *cli.Lines // help and version: read-only, exit 0 on a broken pipe
}

// NewMachine writes to stdout.
func NewMachine(stdout *os.File) *Machine {
	return &Machine{run: cli.NewLines(stdout, false), read: cli.NewLines(stdout, true)}
}

type versionLine struct {
	Type    string `json:"type"`
	Version string `json:"version"`
}

func (m *Machine) Help(h command.HelpDoc) error { return m.read.Emit(h) }
func (m *Machine) Version(v string) error {
	return m.read.Emit(versionLine{Type: "version", Version: v})
}
func (m *Machine) Start(s Start) error { return m.run.Emit(s) }
func (m *Machine) Progress(p Progress) error {
	return m.run.Emit(p)
}
func (m *Machine) Summary(s Summary) error  { return m.run.Emit(s) }
func (m *Machine) Error(e *cli.Error) error { return m.run.Emit(e) }
