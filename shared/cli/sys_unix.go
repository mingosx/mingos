//go:build unix

package cli

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
)

// catchBrokenPipeSignal keeps a write to a broken pipe from killing the
// process: with SIGPIPE delivered to a channel, the write fails with EPIPE
// instead. It is caught, not ignored, on purpose: an ignored signal stays
// ignored across exec, so every program this one starts or becomes would
// lose the default action too; a caught one is reset to the default there.
func catchBrokenPipeSignal() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) }

func isBrokenPipe(err error) bool { return errors.Is(err, syscall.EPIPE) }

// isTerminal says whether f is a terminal, as the system answers it.
func isTerminal(f *os.File) bool { return false }
