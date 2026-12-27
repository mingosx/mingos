package cli

import (
	"bytes"
	"errors"
	"os"
	"runtime"
	"strings"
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

// A crash that ends as Go ends it exits with 2, a wrong command line's code, and
// whoever called tries other arguments for ever.
func TestABugIsToldAsOne(t *testing.T) {
	for name, bug := range map[string]func(Output) int{
		"a crash":                 func(Output) int { panic("out of its mind") },
		"an error without a code": func(o Output) int { return o.Fail(ExitFailed, errors.New("out of its mind")) },
	} {
		var out bytes.Buffer
		o := Output{Stdout: &out}
		if code := guarded(o, func() int { return bug(o) }); code != 4 || !strings.Contains(out.String(), `"internal"`) || !strings.Contains(out.String(), "out of its mind") {
			t.Errorf("%s: exit %d, %s; want 4 and internal", name, code, out.Bytes())
		}
	}
}
