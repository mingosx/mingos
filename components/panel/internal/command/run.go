package command

import (
	"cmp"
	"errors"
	"fmt"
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
			exit, err = show(o, in)
			return nil, err
		},
	})
	return cmp.Or(code, exit)
}

// show has the screen up until it is left, then starts what was chosen there.
// The exit code is the tool's, where this process outlives it. A tool that does
// not start is told here, in the language the screen spoke.
func show(o cli.Output, in Input) (int, error) {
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
	chosen := last.(ui.Model).Chosen()
	if chosen == nil {
		return 0, nil
	}
	if chosen.Says != "" { // the line to be run can be silent for seconds
		fmt.Fprintln(o.Stderr, chosen.Says)
	}
	code, failed := start(*chosen, in.Env)
	if failed != nil {
		o.Word, o.Headings = panelcontract.Name, chosen.Failure.Headings
		return o.Fail(cli.ExitFailed, failed), nil
	}
	return code, nil
}

// start hands the terminal to what was chosen, once what is to run first, if
// anything, has done its part. PWD is put right first: neither changing the
// directory nor starting a program does that, and tools read it.
func start(s ui.Start, env []string) (int, *cli.Error) {
	if s.Dir != "" {
		env = append(slices.DeleteFunc(slices.Clone(env), func(v string) bool { return strings.HasPrefix(v, "PWD=") }), "PWD="+s.Dir)
	}
	say, argv := s.Failure, []string{s.Path}
	if s.Check != nil {
		done, why := check(s.Check, env, say)
		failed := checkFailed
		if s.Installed != nil {
			// Both are needed: cut off from the network the line passes with nothing
			// installed, and broken off at its last step it leaves it registered.
			panel, there := s.Installed()
			done, failed, argv = done && there, installFailed, []string{panel, panelcontract.Name}
		}
		if !done {
			e := failed.Fail(nil, say.Check, s.Name, why)
			e.Hint = cmp.Or(say.CheckHint, e.Hint)
			return 0, e
		}
	}
	code, err := handover.To(argv[0], argv, env)
	if err != nil {
		e := toolFailed.Fail(map[string]string{"program": argv[0], "error": err.Error()}, say.Start, argv[0], err)
		e.Hint = cmp.Or(say.StartHint, e.Hint)
		return 0, e
	}
	return code, nil
}

// check runs a command in front of the user, for as long as it takes, and
// answers whether it passed, and if not why. Ctrl-C is caught while it runs,
// so that the panel stays and waits for it; having been pressed it means no,
// whatever the command then answers. Caught, not ignored: the tool would
// inherit an ignored signal.
func check(argv, env []string, say ui.FailureWords) (passed bool, why string) {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	signal.Stop(interrupted) // one already received is in the channel when this returns
	exit, exited := errors.AsType[*exec.ExitError](err)
	switch {
	case len(interrupted) > 0:
		return false, say.Interrupted
	case exited && exit.ExitCode() >= 0:
		return false, fmt.Sprintf(say.Exited, exit.ExitCode())
	case err != nil:
		return false, err.Error()
	}
	return true, ""
}
