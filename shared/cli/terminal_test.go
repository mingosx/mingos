package cli

import (
	"os"
	"runtime"
	"testing"
)

// A program that reads the answer must get JSON, a person words: the null
// device, a character device as a terminal is, is none; Windows' console is one.
// A Unix terminal, and pipes: the tests of cmd/mingos-install.
func TestOnlyATerminalIsOne(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[*os.File]bool{null: false}
	if runtime.GOOS == "windows" {
		console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		want[console] = true
	}
	for f, want := range want {
		if got := isTerminal(f); got != want {
			t.Errorf("%s: %v; want %v", f.Name(), got, want)
		}
		f.Close()
	}
}
