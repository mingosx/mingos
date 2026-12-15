//go:build windows

package proc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Detach starts cmd in a new process group, out of reach of the console's
// Ctrl-C, which goes to its parent.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// Terminate ends the process pid. Windows has no group signal; only the
// process itself is ended (grandchildren are not reached).
func Terminate(pid int) error { return Kill(pid) }

// Kill ends the process pid. Windows has no group kill without job
// objects; only the process itself is ended (grandchildren are not reached).
func Kill(pid int) error {
	if pid <= 0 {
		return errors.New("proc: no process")
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil // already gone
	}
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func status(ps *os.ProcessState) Status { return Status{Code: ps.ExitCode()} }

// Alive reports whether a process pid can be opened: a process that ended
// while something still holds a handle to it counts as alive.
func Alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}

// GroupGone reports whether no process is left in the group led by pid.
// Windows has no group to look into: the process itself is what is asked.
func GroupGone(pid int) bool { return !Alive(pid) }
