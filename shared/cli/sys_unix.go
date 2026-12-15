//go:build unix

package cli

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// catchBrokenPipeSignal keeps a write to a broken pipe from killing the
// process: with SIGPIPE delivered to a channel, the write fails with EPIPE
// instead. It is caught, not ignored, on purpose: an ignored signal stays
// ignored across exec, so every program this one starts or becomes would
// lose the default action too; a caught one is reset to the default there.
func catchBrokenPipeSignal() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) }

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
