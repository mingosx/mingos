//go:build unix

package command

import "syscall"

// start replaces the root with program: the component keeps the root's
// process, so signals reach it directly and its exit code is the caller's.
// It comes back only when the program cannot be started; the system's
// reason (missing, not executable, not a program) is in the error.
func start(program string, argv, env []string) (int, error) {
	return 0, syscall.Exec(program, argv, env)
}
