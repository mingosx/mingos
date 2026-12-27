package install

import (
	"os"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
)

// Intent 2026-12-26 干净的开局 测什么「Windows 换程序是两次改名」:「第二次改名失败 → 旧程序还在」. Oracle: an update
// taken step by step until the old root is moved aside; the new one's
// temporary file taken away, the next step fails and the old root is back.
func TestWhenTheSecondRenameFailsTheOldProgramIsBack(t *testing.T) {
	c := homeIn(t, t.TempDir())
	a := releaseOf("A")
	put(t, c, a)
	steps, kill := installSteps(t, c, "B")
	defer kill()
	for _, step := range steps {
		if _, err := os.Lstat(c.Places.Root.Path); err == nil {
			if err := step(); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.Remove(layout.TempName(c.Places.Root.Path)); err != nil {
			t.Fatal(err)
		}
		if err := step(); err == nil {
			t.Error("the second rename had nothing to rename, and no error came")
		}
		holds(t, c.Places.Root.Path, a.Files["mingos"])
		return
	}
	t.Fatal("the old root was never moved aside")
}
