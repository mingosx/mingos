package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/mingosx/mingos/shared/cli"
)

// maxVersion bounds what is read of a --version output: an identity is a
// line of a few hundred bytes.
const maxVersion = 64 << 10

// runVersion runs `path --version` with env and returns its stdout once it
// exits 0. The whole run — start, output, exit — is bounded by limit; at
// the limit the program and its process group are ended and waited for.
func runVersion(path string, env []string, limit time.Duration, after func(time.Duration) <-chan time.Time) ([]byte, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := &exec.Cmd{Path: path, Args: []string{path, "--version"}, Env: env, Stdout: pw}
	isolate(cmd)
	err = cmd.Start()
	_ = pw.Close() // the child holds its own copy; the parent's would keep the output from ending
	if err != nil {
		_ = pr.Close()
		return nil, fmt.Errorf("it cannot be started: %v", err)
	}
	type ended struct {
		out     []byte
		readErr error
		waitErr error
	}
	done := make(chan ended, 1)
	cli.Go(func() {
		out, rerr := io.ReadAll(io.LimitReader(pr, maxVersion+1))
		_ = pr.Close() // a program writing on past the bound gets a broken pipe and ends
		done <- ended{out, rerr, cmd.Wait()}
	})
	select {
	case e := <-done:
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
	case <-after(limit):
		killTree(cmd)
		_ = pr.Close() // in case a process outside the group still holds the output open
		<-done
		return nil, fmt.Errorf("its --version did not end within %s; it was ended", limit)
	}
}
