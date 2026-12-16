// Package proc runs the release tool's children — git, go, gh, the built
// programs — one at a time, each to its end within a bound: at the bound,
// or when the caller aborts the tool, the child's whole process group is
// ended, so nothing it started outlives the run.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// grace is how long a child ended at its bound may take to exit before
// it is killed; its process group is killed after it in any case.
const grace = 10 * time.Second

// Cmd is one child to run.
type Cmd struct {
	Path  string    // absolute path of the program
	Args  []string  // its arguments, without the program name
	Env   []string  // its complete environment
	Dir   string    // its working directory
	Stdin io.Reader // nil: the null device
	Limit time.Duration
}

// Result is how a child ended and what it wrote.
type Result struct {
	Exit           int // its exit code; -1 when a signal ended it
	Stdout, Stderr []byte
}

// Err is a failure of the child itself: it could not be started, or it ran
// past its bound or the caller aborted the run and it was ended. A child
// that exits non-zero is not an Err; Run's caller judges the exit code.
type Err struct {
	Cmd    string // the program's base name and its arguments
	Reason string
}

func (e *Err) Error() string { return e.Cmd + ": " + e.Reason }

// Run runs c to its end and returns how it ended.
func Run(ctx context.Context, c Cmd) (Result, error) {
	bounded, cancel := context.WithTimeout(ctx, c.Limit)
	defer cancel()
	cmd := exec.CommandContext(bounded, c.Path, c.Args...)
	cmd.Env, cmd.Dir, cmd.Stdin = c.Env, c.Dir, c.Stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	ownGroup(cmd)
	cmd.Cancel = func() error { return endGroup(cmd.Process.Pid) }
	cmd.WaitDelay = grace
	err := cmd.Run()
	if cmd.Process != nil && bounded.Err() != nil {
		_ = killGroup(cmd.Process.Pid) // what the child started and left behind
	}
	name := describe(c)
	switch {
	case ctx.Err() != nil:
		return Result{}, &Err{name, "aborted by the caller"}
	case bounded.Err() != nil:
		return Result{}, &Err{name, fmt.Sprintf("did not end within %v and was ended", c.Limit)}
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return Result{Exit: exit.ExitCode(), Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}, nil
	case err != nil:
		return Result{}, &Err{name, err.Error()}
	}
	return Result{Exit: 0, Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}, nil
}

func describe(c Cmd) string {
	parts := strings.Split(strings.ReplaceAll(c.Path, "\\", "/"), "/")
	return strings.Join(append([]string{parts[len(parts)-1]}, c.Args...), " ")
}
