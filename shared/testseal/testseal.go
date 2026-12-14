// Package testseal is the sealing module every test package goes through:
// its TestMain calls Main (or Run) before any code under test runs.
//
// Stub written by the tester. Run and Main only pass straight through to
// m.Run so that other packages' tests still execute; Seal does nothing.
// The developer replaces all three bodies.
package testseal

import (
	"os"
	"testing"
)

// Runner is what Run needs from *testing.M.
type Runner interface{ Run() int }

// Seal rewrites the test process's reach into irreversible real resources
// (the home directory first) into values that cannot be created, and pins
// host-dependent process attributes.
func Seal() error { return nil }

// Run applies seal, runs the positive control, and only then calls m.Run.
// When the control does not pass, m.Run is never called and Run returns a
// non-zero code.
func Run(m Runner, seal func() error) int { return m.Run() }

// Main is Run(m, Seal) followed by os.Exit.
func Main(m *testing.M) { os.Exit(Run(m, Seal)) }
