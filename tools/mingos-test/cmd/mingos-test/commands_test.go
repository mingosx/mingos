//go:build unix

package main

import (
	"encoding/json"
	"slices"
	"testing"
)

// Review r1 of the code, 低-1: help listed a command word the parser took
// for a test name. Oracle: dev standard 3.5 (the self-description and the
// parser come from one definition) and 3.6「每个位置参数只有一种语义」— every
// command word help reports is taken as that command: typed alone in a
// green sample, it is never named as a test in the run's scope. (A command
// that needs more than its word, such as verdict without a commit, may
// refuse the line; it must not run it as a test name.)
//
//mingos:tier 2
func TestEveryCommandWordInHelpIsTakenAsACommand(t *testing.T) {
	t.Parallel()
	r := runEntryRaw(t, runSpec{dir: t.TempDir(), args: []string{"--help"}})
	var h struct {
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(r.stdout, &h); err != nil || len(h.Commands) == 0 {
		t.Fatalf("help lists no commands (err %v):\n%s", err, r.stdout)
	}
	for _, c := range h.Commands {
		s := newSample(t, "green", nil)
		got := runEntry(t, runSpec{dir: s.dir, args: []string{c.Name}})
		var term struct {
			Scope struct {
				Named []string `json:"named"`
			} `json:"scope"`
		}
		_ = json.Unmarshal(got.terminal, &term)
		if slices.Contains(term.Scope.Named, c.Name) {
			t.Errorf("command word %q from help was run as a test name: exit %d, terminal %s", c.Name, got.exitCode, got.terminal)
		}
	}
}
