package command

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	panelcontract "github.com/mingosx/mingos/components/panel/contract"
	"github.com/mingosx/mingos/components/panel/internal/ui"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/handover"
)

// Input is everything the entry read from the outside world.
type Input struct {
	spacecontract.Context
	Base basedir.Env
	Args []string
}

// Run carries out one call of the panel and returns its exit code. Once a tool
// is chosen it does not come back on macOS and Linux: the panel has become the
// tool.
func Run(o cli.Output, in Input) int {
	own, _ := basedir.Mingos(in.Base) // the screen reports a missing home when it is asked for
	exit := cli.ExitOK
	code := o.Run(in.Args, help(own), map[string]func(cli.Line) (cli.Result, error){
		panelcontract.Name: func(cli.Line) (_ cli.Result, err error) {
			if !o.Terminal {
				return nil, cli.WrongLine(contract.Name+" "+panelcontract.Name, "the panel is a screen for a person at a terminal, and stdout is none")
			}
			exit, err = show(in)
			return nil, err
		},
	})
	return cmp.Or(code, exit)
}

// show has the screen up until it is left, then starts what was chosen there.
// The exit code is the tool's, where this process outlives it.
func show(in Input) (int, error) {
	m, err := ui.New(ui.Input{Context: in.Context, Base: in.Base})
	if err != nil {
		return 0, err
	}
	last, err := tea.NewProgram(m, tea.WithEnvironment(in.Env)).Run()
	if errors.Is(err, tea.ErrInterrupted) { // a signal from outside: left, as by esc
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if chosen := last.(ui.Model).Chosen(); chosen != nil {
		return start(*chosen, in.Env)
	}
	return 0, nil
}

// start hands the terminal to the tool, once the user's own check, if there is
// one, has said yes. PWD is put right first: neither changing the directory nor
// starting a program does that, and tools read it.
func start(s ui.Start, env []string) (int, error) {
	env = append(slices.DeleteFunc(slices.Clone(env), func(v string) bool { return strings.HasPrefix(v, "PWD=") }), "PWD="+s.Dir)
	if s.Check != nil {
		if err := check(s.Check, env); err != nil {
			return 0, checkFailed.Fail(nil, "the check before %s did not pass (%v), so %s was not started", s.Name, err, s.Name)
		}
	}
	code, err := handover.To(s.Path, []string{s.Path}, env)
	if err != nil {
		return 0, toolFailed.Fail(map[string]string{"program": s.Path, "error": err.Error()}, "cannot start %s: %v", s.Path, err)
	}
	return code, nil
}

// check runs the user's command in front of them, for as long as it takes.
// Ctrl-C is caught while it runs, so that the panel stays and waits for it;
// having been pressed it means no, whatever the command then answers. Caught,
// not ignored: the tool would inherit an ignored signal.
func check(argv, env []string) error {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	signal.Stop(interrupted) // one already received is in the channel when this returns
	if len(interrupted) > 0 {
		return errors.New("interrupted")
	}
	return err
}
