package cli

import (
	"os"
	"runtime"
	"testing"
)

// Intent 2026-12-27 贴一行就真装上 怎么做「只看标准输出是不是终端，用系统的判定原语」; 测什么「管道与空设备」, 「Windows 上只测
// 判定那一个函数」. Oracle: the null device, a character device as a terminal is, is
// none; Windows' console is one. A Unix terminal, and pipes: the tests of
// cmd/mingos-install.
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
