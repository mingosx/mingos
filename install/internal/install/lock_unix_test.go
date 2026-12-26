//go:build unix

package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/release"
)

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「干活时再抢一次锁 → 报忙，装与卸都是」. Oracle: the
// record of an installed A is a named pipe, so the word stands still at the
// first thing it reads of the home: asked for then, the lock is taken. Let
// through, the word ends well, and whoever asks all the while gets the lock
// only when the record, the last file a word touches, is as the word leaves
// it. The programs are big, so that a word at work without the lock takes
// far longer than asking for it.
func TestTheLockIsHeldWhileAWordIsAtWork(t *testing.T) {
	for name, word := range words {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			put(t, c, bigReleaseOf("A"))
			// Keeps an uninstall from removing the lock's directory, in which
			// macOS answers EINVAL to whoever makes a file at that moment.
			if err := os.WriteFile(filepath.Join(filepath.Dir(c.Places.Lock), "another's"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			path := c.Places.Receipt
			record, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o644); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := word(c, bigReleaseOf("B"))
				// The open below waits for a reader; a word that never was one
				// leaves that to this.
				if r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
					t.Cleanup(func() { r.Close() })
				}
				done <- err
			}()
			pipe, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			second, err := lock.Acquire(c.Places.Lock, 0)
			if err != lock.ErrBusy {
				t.Errorf("at work, asking for the lock got %v; want ErrBusy", err)
			}
			if err == nil {
				second.Release()
			}
			// A plain file takes the pipe's place, for whoever reads it again.
			if err := os.WriteFile(path+".plain", record, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".plain", path); err != nil {
				t.Fatal(err)
			}
			if _, err := pipe.Write(record); err != nil {
				t.Error(err)
			}
			if err := pipe.Close(); err != nil {
				t.Error(err)
			}
			var next *lock.Lock
			err = lock.ErrBusy
			// Without the pause a wait makes between two tries; the file is not
			// there at the moment an uninstall removes it.
			for until := time.Now().Add(time.Minute); (err == lock.ErrBusy || errors.Is(err, fs.ErrNotExist)) && time.Now().Before(until); {
				next, err = lock.Acquire(c.Places.Lock, 0)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer next.Release()
			found, _ := os.ReadFile(path) // none after an uninstall
			if err := <-done; err != nil {
				t.Errorf("let through: %v", err)
			}
			if left, _ := os.ReadFile(path); !bytes.Equal(found, left) {
				t.Errorf("the lock was free while the record was %q; the word left it %q", found, left)
			}
		})
	}
}

func bigReleaseOf(commit string) release.Release {
	rel := releaseOf(commit)
	for name, f := range rel.Files {
		f.Data = bytes.Repeat(f.Data, 1<<20)
		rel.Files[name] = f
	}
	return rel
}
