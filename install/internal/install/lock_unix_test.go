//go:build unix

package install

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
)

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「干活时再抢一次锁 → 报忙，装与卸都是」. Oracle: the
// record of an installed A is a named pipe, so the word stands still at the
// first thing it reads of the home: asked for then, the lock is taken. Let
// through, the word ends well.
func TestTheLockIsHeldWhileAWordIsAtWork(t *testing.T) {
	for name, word := range words {
		t.Run(name, func(t *testing.T) {
			c := newHome(t)
			put(t, c, releaseOf("A"))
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
				err := word(c)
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
			second, err := lock.Acquire(c.Places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep})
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
			if err := <-done; err != nil {
				t.Errorf("let through: %v", err)
			}
		})
	}
}
