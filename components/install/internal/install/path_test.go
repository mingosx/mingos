package install

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Told that mingos is installed, a user whose PATH lacks it, or finds another
// mingos first, would run nothing or the wrong one. Entries that are not absolute
// name the working directory, which never counts; and a link to mingos, which he
// may have made himself, is no other one to warn him of.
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
		link, linked := filepath.Join(t.TempDir(), "bin"), t.TempDir()
		if err := errors.Join(os.Symlink(bin, link), os.Symlink(c.command(), filepath.Join(linked, name))); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row{[]string{link, early}, true, ""}, row{[]string{linked, bin}, true, ""})
	}
	for _, r := range rows {
		c.PathList = strings.Join(r.path, string(filepath.ListSeparator))
		got, err := Install(c.of("A"), releaseOf("A"))
		if err != nil {
			t.Fatal(err)
		}
		if (got.PathHint == "") != r.onPath || got.ShadowedBy != r.before {
			t.Errorf("PATH %q: hint %q, shadowed by %q; on PATH: %v, want %q", r.path, got.PathHint, got.ShadowedBy, r.onPath, r.before)
		}
	}
}
