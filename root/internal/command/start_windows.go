//go:build windows

package command

import (
	"os"
	"os/exec"
	"os/signal"
)

// start runs program as a child — Windows has no way to replace a process
// — and returns its exit code once it ends. Ctrl-C reaches every process on
// the console: the child handles its own, and the root ignores it and
// keeps waiting, so the child's ending is still the one reported. The
// error is set only when the program could not be started.
func start(program string, argv, env []string) (int, error) {
	signal.Ignore(os.Interrupt)
	cmd := &exec.Cmd{Path: program, Args: argv, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	_ = cmd.Wait() // the streams are the root's own files: an error here is the child's ending, in ProcessState
	return cmd.ProcessState.ExitCode(), nil
}
