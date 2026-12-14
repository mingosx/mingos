// Package wrap is the -exec layer: go test starts it in place of each test
// program, in the package's source directory. It starts the test program
// with only the sealed environment (testseal.Environ), its own temporary
// directory and stdin on the null device, in a process group of its own;
// it times the program against the package's limit and at the limit kills
// the whole group; and it always collects the group when the program ends.
//
// It is transparent otherwise: the program's output goes straight to go
// and its ending (exit code or signal) is passed through. Its own failures
// and the time limit end it with the codes in command.WrapperCodes.
//
// The run that starts go writes a Config for the wrappers to read and reads
// back the records they leave (Records); this package owns both formats.
package wrap

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// EnvConfig names the variable that tells the program it runs as the -exec
// layer and where its Config is.
const EnvConfig = "MINGOS_TEST_EXEC_CONFIG"

// Config is what every wrapper of one run reads.
type Config struct {
	Records  string             `json:"records"`  // directory for the wrappers' records
	Tmp      string             `json:"tmp"`      // parent of each test program's TMPDIR
	Packages map[string]Package `json:"packages"` // by the real path of the package directory
}

// Package is what one test package's wrapper needs.
type Package struct {
	ImportPath string        `json:"import_path"`
	Run        string        `json:"run"`   // -test.run pattern selecting exactly its selected tests
	Limit      time.Duration `json:"limit"` // time the test program may take
}

// RealDir is the key of a package directory in Config.Packages.
func RealDir(dir string) (string, error) { return filepath.EvalSymlinks(dir) }

// WriteConfig stores c as path.
func WriteConfig(path string, c Config) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Records is what the wrappers of one run left behind.
type Records struct {
	TimedOut map[string]time.Duration // import path → the limit it hit
	Running  []int                    // process groups whose wrapper died before collecting them
}

// record file names: start-<wrapper pid>.json while the test program's
// group is alive, timeout-<wrapper pid>.json when it hit its limit.
type startRecord struct {
	Group int `json:"group"`
}

type timeoutRecord struct {
	ImportPath string        `json:"import_path"`
	Limit      time.Duration `json:"limit"`
}

// ReadRecords reads every record in dir.
func ReadRecords(dir string) (Records, error) {
	r := Records{TimedOut: map[string]time.Duration{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return r, err
	}
	for _, e := range entries {
		name := e.Name()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return r, err
		}
		switch {
		case strings.HasPrefix(name, "start-"):
			var s startRecord
			if err := json.Unmarshal(data, &s); err != nil {
				return r, fmt.Errorf("record %s: %v", name, err)
			}
			r.Running = append(r.Running, s.Group)
		case strings.HasPrefix(name, "timeout-"):
			var t timeoutRecord
			if err := json.Unmarshal(data, &t); err != nil {
				return r, fmt.Errorf("record %s: %v", name, err)
			}
			r.TimedOut[t.ImportPath] = t.Limit
		}
	}
	return r, nil
}

// writeRecord replaces dir/name with v: written to a temporary file in the
// same directory first, then renamed, so a reader never sees half a record.
func writeRecord(dir, name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-")
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if werr != nil {
		_ = os.Remove(f.Name())
	}
	return werr
}

func recordName(kind string) string { return kind + "-" + strconv.Itoa(os.Getpid()) + ".json" }
