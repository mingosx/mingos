// Package gocmd starts the go command the way mingos-test wants every go
// child started: one binary, one environment, one working directory.
package gocmd

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// NoVCSStamp turns off Go's version-control stamping for main packages.
// Every go child that loads packages (list, test) passes it: stamping runs
// git status (which rewrites the repository's index) and records each
// commit under the module cache in the home, and mingos-test reads the
// commit itself.
const NoVCSStamp = "-buildvcs=false"

// Go is a go command bound to its environment and working directory.
type Go struct {
	Path string   // absolute path of the go binary
	Env  []string // complete environment of every go child
	Dir  string   // working directory
}

// Command builds a go command; the caller starts it.
func (g Go) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, g.Path, args...)
	cmd.Env = g.Env
	cmd.Dir = g.Dir
	return cmd
}

// Output runs a go command to its end and returns its stdout. A failure
// carries go's own stderr.
func (g Go) Output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := g.Command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("go %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
