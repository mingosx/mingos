//go:build !darwin && !linux

package testseal

// processArgs has no implementation here: on these systems the seal cannot
// tell how the test process was started, and lets every run through.
func processArgs(int) ([]string, error) { return nil, nil }
