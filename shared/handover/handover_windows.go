// Package handover passes what this process was started for on to another
// program: the root to a component, the panel to an AI tool.
package handover

import (
	"os"
	"os/exec"
	"os/signal"
)

// To runs program as a child — Windows has no way to replace a process — and
// returns its exit code once it ends. Ctrl-C reaches every process on the
// console: the child handles its own, and this one catches it, does nothing
// and keeps waiting, so the child's ending is still the one reported. It is
// caught, not ignored, on purpose: for an ignored signal Go's console handler
// still answers "not handled", and Windows then ends this process and leaves
// the child behind. The error is set only when the program could not be
// started.
func To(program string, argv, env []string) (int, error) {
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	cmd := &exec.Cmd{Path: program, Args: argv, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	_ = cmd.Wait() // the streams are this process's own files: an error here is the child's ending, in ProcessState
	return cmd.ProcessState.ExitCode(), nil
}
