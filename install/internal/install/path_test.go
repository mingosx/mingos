package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Told that mingos is installed, a user whose PATH lacks it, or finds another
// mingos first, would run nothing or the wrong one. Entries that are not absolute
// name the working directory, which never counts.
func TestWhichMingosPathFinds(t *testing.T) {
	c := homeIn(t, t.TempDir())
	bin, name := filepath.Split(c.command())
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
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
		{[]string{t.TempDir(), filepath.Clean(bin)}, true, ""},
		{[]string{bin, early}, true, ""},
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
		c.PathList = strings.Join(r.path, string(filepath.ListSeparator))
		got, err := Install(c.of("A"), releaseOf("A"))
		if err != nil {
			t.Fatal(err)
		}
		if got.OnPath != r.onPath || (got.PathHint == "") != r.onPath || got.ShadowedBy != r.before {
			t.Errorf("PATH %q: %v, hint %q, shadowed by %q; want %v, %q", r.path, got.OnPath, got.PathHint, got.ShadowedBy, r.onPath, r.before)
		}
	}
}
