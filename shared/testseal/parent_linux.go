//go:build linux

package testseal

import (
	"os"
	"strconv"
	"strings"
)

// processArgs returns the argument vector of the process pid, from
// /proc/<pid>/cmdline (NUL-terminated arguments).
func processArgs(pid int) ([]string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00"), nil
}
