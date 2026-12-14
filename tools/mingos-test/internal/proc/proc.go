// Package proc starts child processes in process groups of their own and
// collects whole groups, so nothing a test program starts outlives it.
package proc

import (
	"os"
	"os/exec"
)

// Status is how a child process ended: an exit code, or the signal that
// killed it (Signal non-nil, Code -1).
type Status struct {
	Code   int
	Signal os.Signal
}

// Ended reads how a finished command ended.
func Ended(cmd *exec.Cmd) Status {
	if cmd.ProcessState == nil {
		return Status{Code: -1}
	}
	return status(cmd.ProcessState)
}
