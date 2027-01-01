package layout_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// A component left out of the table is released and never installed, and of two
// that claim one word only one is ever started; nothing else tells of either.
func TestTheTableHasEveryProgramOfTheRepositoryAndNoWordTwice(t *testing.T) {
	home := t.TempDir()
	p, err := layout.Resolve(basedir.Env{Home: home, LocalAppData: home, UserProfile: home})
	if err != nil {
		t.Fatal(err)
	}
	var programs, words []string
	for _, program := range p.Programs {
		programs = append(programs, program.Name)
		for _, word := range program.Words {
			if slices.Contains(words, word.Name) {
				t.Errorf("the word %q is claimed twice", word.Name)
			}
			words = append(words, word.Name)
		}
	}
	made, _ := filepath.Glob("../../../../*/cmd/*/main.go")
	components, _ := filepath.Glob("../../../*/cmd/*/main.go")
	made = append(made, components...)
	for i := range made {
		made[i] = filepath.Base(filepath.Dir(made[i]))
	}
	slices.Sort(programs)
	slices.Sort(made)
	if !slices.Equal(programs, made) {
		t.Errorf("the table has the programs %q; the repository makes %q (root/cmd/<program> or components/<component>/cmd/<program>)", programs, made)
	}
}
