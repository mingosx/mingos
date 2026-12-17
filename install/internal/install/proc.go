package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"time"

	"github.com/mingosx/mingos/shared/cli"
)

// maxVersion bounds what is read of a --version output: an identity is a
// line of a few hundred bytes.
const maxVersion = 64 << 10

// endGrace bounds the wait for a program once it has been ended. On Unix
// closing the read end ends a pending read, so the grace bounds what is
// left: the wait for the killed group. On Windows, Go 1.27.4's Close of a
// pipe calls CancelIoEx on it and then waits for the pending read to return
// (internal/poll/fd_windows.go); whether that ends the read was not run on
// Windows, so no bound is claimed there for a child left holding the output.
const endGrace = 5 * time.Second

// AbortedError is a run the caller aborted by a signal while a program's
// --version ran; the program and its process group were ended.
type AbortedError struct{ Signal os.Signal }

func (e *AbortedError) Error() string { return "aborted by " + e.Signal.String() }

// runVersion runs `path --version` with env and returns its stdout once it
// exits 0. The whole run — start, output, exit — is bounded by limit. At
// the limit, or when the caller aborts the installer, the program and its
// process group are ended and waited for, that wait bounded by endGrace
// (on Unix; see endGrace for Windows).
func runVersion(path string, env []string, limit time.Duration, after func(time.Duration) <-chan time.Time) ([]byte, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	aborts := make(chan os.Signal, 1)
	signal.Notify(aborts, cli.AbortSignals...)
	defer signal.Stop(aborts)
	cmd := &exec.Cmd{Path: path, Args: []string{path, "--version"}, Env: env, Stdout: pw}
	isolate(cmd)
	err = cmd.Start()
	_ = pw.Close() // the child holds its own copy; the parent's would keep the output from ending
	if err != nil {
		_ = pr.Close()
		return nil, fmt.Errorf("it cannot be started: %v", err)
	}
	done := make(chan ended, 1)
	cli.Go(func() {
		out, rerr := io.ReadAll(io.LimitReader(pr, maxVersion+1))
		_ = pr.Close() // a program writing on past the bound gets a broken pipe and ends
		done <- ended{out, rerr, cmd.Wait()}
	})
	var why error
	select {
	case e := <-done:
		return e.result()
	case <-after(limit):
		why = fmt.Errorf("its --version did not end within %s", limit)
	case sig := <-aborts:
		why = &AbortedError{Signal: sig}
	}
	killTree(cmd)
	_ = pr.Close() // in case a process outside the group still holds the output open
	select {
	case <-done:
		return nil, why
	case <-after(endGrace):
		return nil, fmt.Errorf("%w; ended, it did not go away within %s", why, endGrace)
	}
}

type ended struct {
	out     []byte
	readErr error
	waitErr error
}

func (e ended) result() ([]byte, error) {
	var exit *exec.ExitError
	switch {
	case e.readErr != nil:
		return nil, fmt.Errorf("its output could not be read: %v", e.readErr)
	case errors.As(e.waitErr, &exit):
		return nil, fmt.Errorf("its --version exited %d", exit.ExitCode())
	case e.waitErr != nil:
		return nil, e.waitErr
	case len(e.out) > maxVersion:
		return nil, fmt.Errorf("its --version printed more than %d bytes", maxVersion)
	}
	return e.out, nil
}
