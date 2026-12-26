package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Intent 测什么「PATH 里没有那个目录时只提示」「PATH 更前面有别的 `mingos` 抢在前头时如实报出」; 怎么做「PATH 比对按文件身
// 份比」. Oracle: by hand per row, whether the root is found by its name and
// which mingos is found before it. Entries that are not absolute name the
// working directory, which never counts (开发标准 2.5).
func TestWhichMingosPathFinds(t *testing.T) {
	c := homeIn(t, t.TempDir())
	put(t, c, releaseOf("A"))
	bin, name := filepath.Split(c.Places.Root.Path)
	bin = filepath.Clean(bin)
	early := t.TempDir()
	if err := os.WriteFile(filepath.Join(early, name), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(bin)
	type row struct {
		path   []string
		onPath bool
		before string
	}
	rows := []row{
		{[]string{t.TempDir()}, false, ""},
		{[]string{t.TempDir(), bin}, true, ""},
		{[]string{bin + string(filepath.Separator), early}, true, ""},
		{[]string{early, bin}, true, filepath.Join(early, name)},
		{[]string{"", ".", t.TempDir()}, false, ""},
	}
	if runtime.GOOS != "windows" { // making a link takes a right of its own there
		link := filepath.Join(t.TempDir(), "bin")
		if err := os.Symlink(bin, link); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row{[]string{link, early}, true, ""})
	}
	for _, r := range rows {
		on, before := lookPath(strings.Join(r.path, string(filepath.ListSeparator)), c.Places.Root.Path)
		if on != r.onPath || before != r.before {
			t.Errorf("PATH %q: %v, %q; want %v, %q", r.path, on, before, r.onPath, r.before)
		}
	}
}
