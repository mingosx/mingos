package install

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/mingosx/mingos/components/install/internal/lock"
	"github.com/mingosx/mingos/shared/cli"
)

// TestHoldTheLock is the process the next test kills: given a home after the
// flags, it holds its lock, says so and stays. Given none it has nothing to do.
func TestHoldTheLock(t *testing.T) {
	home := flag.Arg(0)
	if home == "" {
		return
	}
	letGo, busy := lock.Hold(home)
	defer letGo()
	fmt.Println("busy:", busy)
	_, _ = io.Copy(io.Discard, os.Stdin) // ends when the test that started it does
}

// Two installers at work in one home at a time leave half of each, and both
// say that they are done. Oracle: another process at work: each word says busy
// and writes nothing; once that process is killed, each does its job.
func TestOnlyOneIsAtWorkInAHome(t *testing.T) {
	for name, word := range words {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			put(t, c, releaseOf("A"))
			other := exec.Command(os.Args[0], "-test.run=^TestHoldTheLock$", dir)
			if _, err := other.StdinPipe(); err != nil {
				t.Fatal(err)
			}
			out, err := other.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := other.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = other.Process.Kill() }() // may be gone already
			// Whoever waits for it instead of saying busy waits no longer than this.
			defer time.AfterFunc(30*time.Second, func() { _ = other.Process.Kill() }).Stop()
			if line, err := bufio.NewReader(out).ReadString('\n'); line != "busy: false\n" {
				t.Fatalf("the other said %q (%v)", line, err)
			}
			before := tree(t, dir)
			outcome, err := word(c, releaseOf("B"))
			var e *cli.Error
			if !errors.As(err, &e) || e.Code != "busy" {
				t.Errorf("while another is at work: %q, %v; want busy", outcome, err)
			}
			sameTree(t, before, tree(t, dir))
			if err := other.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = other.Wait() // it was killed: that is no news
			if outcome, err := word(c, releaseOf("B")); err != nil {
				t.Errorf("the other killed: %q, %v", outcome, err)
			}
		})
	}
}

// Where the system gives no lock, an install must go on without: a line that
// answers busy whenever it is pasted again is no way out. Oracle: a home that
// cannot be opened, though what is in it can be written.
func TestAHomeThatCannotBeLockedIsInstalledInto(t *testing.T) {
	if runtime.GOOS == "windows" {
		return // no home is opened for the lock there
	}
	c := homeIn(t, t.TempDir())
	if err := os.Chmod(c.Places.Home, 0o311); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(c.Places.Home, 0o755) // or it could not be removed
	put(t, c, releaseOf("A"))
	if _, err := Uninstall(c); err != nil {
		t.Error(err)
	}
}
