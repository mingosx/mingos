//go:build unix

package release_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/components/install/internal/release"
	"github.com/mingosx/mingos/shared/cli"
)

// root is a release whose root is a shell script; it writes its process id
// into ran, beside itself, when it is run as `<root> --version` with env.
func root(t *testing.T, mode os.FileMode, end string) (rel release.Release, ran string) {
	t.Helper()
	dir := t.TempDir()
	rel = release.Release{Dir: dir}
	script := "#!/bin/sh\n[ \"$*\" = --version ] && [ \"$GIVEN\" = yes ] && echo $$ >\"${0%/*}/ran\"\n" + end + "\n"
	if err := os.WriteFile(filepath.Join(dir, "mingos_"+runtime.GOOS+"_"+runtime.GOARCH), []byte(script), mode); err != nil {
		t.Fatal(err)
	}
	return rel, filepath.Join(dir, "ran")
}

var env = []string{"GIVEN=yes"}

// A root that does not run must not be installed: the screen would say it is,
// and the command then not start. Whoever sees it needs the cause as it was
// said, and to know that nothing was installed; to paste the line again brings
// the same program. Oracle: that, and the hanging one refused long before it
// would end, its process, if it came to be, gone.
func TestARootThatFailsOrHangsDoesNotStart(t *testing.T) {
	for name, r := range map[string]struct{ end, said string }{
		"exits 7":           {"exit 7", "exit status 7"},
		"says why, exits 7": {"echo out of its mind >&2; exit 7", "out of its mind"},
		"hangs":             {"/bin/sleep 35", "no answer"}, // a child, which outlives it and holds its output
		"is not let run":    {"", "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			rel, ran := root(t, 0o755, r.end)
			path := filepath.Join(rel.Dir, "mingos_"+runtime.GOOS+"_"+runtime.GOARCH)
			if r.end == "" { // one that only somebody else may execute
				if err := os.Chmod(path, 0o601); err != nil {
					t.Fatal(err)
				}
			}
			limit := time.Minute // a busy machine takes its time to start one
			if name == "hangs" {
				limit = time.Second
			}
			began := time.Now()
			err := rel.Starts(env, limit)
			var e *cli.Error
			if !errors.As(err, &e) || e.Code != "release_wont_start" {
				t.Fatalf("got %v; want release_wont_start", err)
			}
			details, _ := json.Marshal(e.Details) // as the caller gets them
			var named struct{ Path string }
			if _ = json.Unmarshal(details, &named); named.Path != path {
				t.Errorf("details %s; want the path %s", details, path)
			}
			if !strings.Contains(e.Message, r.said) || !strings.Contains(e.Hint, "nothing was installed") {
				t.Errorf("%q, hint %q; want %q and that nothing was installed", e.Message, e.Hint, r.said)
			}
			if strings.Contains(e.Hint, cli.InstallLine) || strings.Contains(e.Hint, "again") {
				t.Errorf("hint %q; the same line brings the same program", e.Hint)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("took %s with a limit of %s", took, limit)
			}
			id, _ := os.ReadFile(ran)
			if pid, err := strconv.Atoi(strings.TrimSpace(string(id))); err == nil && syscall.Kill(pid, 0) == nil {
				t.Errorf("process %d still runs", pid)
			}
		})
	}
}

// A downloaded program comes without its execute bit: that must stop no
// install.
func TestARootThatEndsWithZeroStartsWithoutTheExecuteBitToo(t *testing.T) {
	for name, mode := range map[string]os.FileMode{"executable": 0o755, "as downloaded": 0o644} {
		t.Run(name, func(t *testing.T) {
			rel, ran := root(t, mode, "echo anything")
			if err := rel.Starts(env, time.Minute); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(ran); err != nil {
				t.Errorf("the root was not run with --version and the environment given: %v", err)
			}
		})
	}
}
