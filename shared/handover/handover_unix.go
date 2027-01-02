//go:build unix

// Package handover passes what this process was started for on to another
// program: the root to a component, the panel to an AI tool.
package handover

import "syscall"

// To replaces this process with program: signals reach it directly and its
// exit code is the caller's. It comes back only when the program cannot be
// started; the system's reason (missing, not executable, not a program) is in
// the error.
func To(program string, argv, env []string) (int, error) {
	return 0, syscall.Exec(program, argv, env)
}
