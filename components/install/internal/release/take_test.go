package release

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/shared/cli"
)

// two are the programs of the releases here.
var two = []layout.Program{{Name: "one"}, {Name: "other"}}

// file is the name of program in a release for this system, written out.
func file(program string) string {
	name := program + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// A release that did not come down whole must not be installed. Oracle: a
// release directory with one thing changed, refused as release_unusable; as it
// was, and beside files of other systems and ones nobody lists, it is taken.
func TestOnlyAWholeReleaseIsTaken(t *testing.T) {
	type release map[string]string // file name to content
	self, err := os.Executable()   // a Go program
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(release){
		"":                               func(release) {},
		"no SHA256SUMS":                  func(r release) { delete(r, "SHA256SUMS") },
		"SHA256SUMS cut short":           func(r release) { r["SHA256SUMS"] = r["SHA256SUMS"][:len(r["SHA256SUMS"])/2] },
		"a program changed":              func(r release) { r[file("one")] += "." },
		"a program not listed":           func(r release) { r["SHA256SUMS"] = strings.Replace(r["SHA256SUMS"], file("other"), "x", 1) },
		"a program listed and not there": func(r release) { delete(r, file("one")) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := release{file("one"): string(program), file("other"): string(program), "one_plan9_mips": "for another system"}
			sums := ""
			for _, name := range slices.Sorted(maps.Keys(files)) {
				sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(files[name])), name)
			}
			files["SHA256SUMS"], files[".DS_Store"] = sums, "Finder's"
			change(files)
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Take(dir, two)
			var e *cli.Error
			if refused := errors.As(err, &e) && e.Code == "release_unusable"; refused != (name != "") || !refused && err != nil {
				t.Errorf("got %v; want it refused as release_unusable: %v", err, name != "")
			}
		})
	}
}
