//go:build unix

package cli

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func ignoreBrokenPipeSignal() { signal.Ignore(syscall.SIGPIPE) }

func isBrokenPipe(err error) bool { return errors.Is(err, syscall.EPIPE) }

// AbortSignals are the signals by which a caller aborts a command.
var AbortSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}

// ExitBySignal ends the process the way POSIX marks an abort: by the signal
// itself, with its default action restored.
func ExitBySignal(sig os.Signal) {
	s, ok := sig.(syscall.Signal)
	if !ok {
		os.Exit(LastFailure)
	}
	signal.Reset(s)
	_ = syscall.Kill(os.Getpid(), s)
	time.Sleep(time.Second) // delivery is asynchronous; the default action ends us here
	os.Exit(128 + int(s))
}

// CanColor reports whether colour escapes written to f are drawn as
// colour: on POSIX that is f being a terminal.
func CanColor(f *os.File) bool { return IsTerminal(f) }
