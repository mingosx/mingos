//go:build unix

package release_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
)

// root is a release whose root is a shell script; it writes its process id
// into ran, beside itself, when it is run as `<root> --version` with env.
func root(t *testing.T, mode os.FileMode, end string) (rel release.Release, ran string) {
	t.Helper()
	dir := t.TempDir()
	rel = release.Release{Dir: dir, Files: map[string]release.File{"mingos": {Name: "mingos_test"}}}
	script := "#!/bin/sh\n[ \"$*\" = --version ] && [ \"$GIVEN\" = yes ] && echo $$ >\"${0%/*}/ran\"\n" + end + "\n"
	if err := os.WriteFile(filepath.Join(dir, "mingos_test"), []byte(script), mode); err != nil {
		t.Fatal(err)
	}
	return rel, filepath.Join(dir, "ran")
}

var env = []string{"GIVEN=yes"}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「退非 0、挂住 → 拒绝」; 怎么做「时限由调用方传，测试传短的」.
// Oracle: release_wont_start, the hanging one long before it would end, and
// its process, if it came to be, is gone.
func TestARootThatFailsOrHangsDoesNotStart(t *testing.T) {
	for name, end := range map[string]string{"exits 7": "exit 7", "hangs": "exec /bin/sleep 60"} {
		t.Run(name, func(t *testing.T) {
			rel, ran := root(t, 0o755, end)
			began := time.Now()
			err := rel.Starts(env, time.Second)
			var e *program.Error
			if !errors.As(err, &e) || e.Code != "release_wont_start" {
				t.Errorf("got %v; want release_wont_start", err)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("took %s with a limit of one second", took)
			}
			id, _ := os.ReadFile(ran)
			if pid, err := strconv.Atoi(strings.TrimSpace(string(id))); err == nil && syscall.Kill(pid, 0) == nil {
				t.Errorf("process %d still runs", pid)
			}
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「下载来的程序没有执行权限 → 照样装成」; 怎么做「只跑根的
// `--version`，看它自己结束、退 0」「不比第二遍」. Oracle: the root was run and
// what it prints is not judged, whether or not it came executable.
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
