//go:build unix

package contract_test

// The manifests are written out byte for byte; the one cut short is a good
// one, cut.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
)

const known = contract.FormatVersion

func manifestJSON(reader int, program, extra string, words ...string) string {
	ws := ""
	for i, w := range words {
		if i > 0 {
			ws += ", "
		}
		ws += fmt.Sprintf(`{"name": %q, "description": "says %s"}`, w, w)
	}
	return fmt.Sprintf(`{"min_reader_version": %d, "program": %q, "words": [%s]%s}`, reader, program, ws, extra)
}

// A manifest misread sends a word to the wrong program, or takes a good
// component away. Oracle: FORMAT.md — a good manifest decodes to its program
// and words, a field added later ignored; the others come back with the
// problem --help will show.
func TestDecodeJudgesOneManifest(t *testing.T) {
	const program = "/opt/c/bin/c"
	good := manifestJSON(known, program, "", "context", "a1")
	context := contract.Word{Name: "context", Description: "says context"}
	for name, r := range map[string]struct {
		data  string
		words []contract.Word
	}{
		"good":                  {good, []contract.Word{context, {Name: "a1", Description: "says a1"}}},
		"no word":               {manifestJSON(known, program, ""), nil},
		"a field added later":   {manifestJSON(known, program, `, "icon": "c.png"`, "context"), []contract.Word{context}},
		"one added in its word": {strings.Replace(manifestJSON(known, program, "", "context"), `"name"`, `"icon": "c.png", "name"`, 1), []contract.Word{context}},
	} {
		if m, bad := contract.Decode([]byte(r.data)); bad != nil || m.Program != program || !slices.Equal(m.Words, r.words) {
			t.Errorf("%s: %+v, %v; want program %s and words %+v", name, m, bad, program, r.words)
		}
	}
	for _, r := range []struct {
		name, data string
		want       contract.Problem
	}{
		{"cut short", good[:len(good)/2], "unparsable"},
		{"empty", "", "unparsable"},
		{"no version", `{"program": "/opt/c/bin/c", "words": []}`, "unparsable"},
		{"for newer readers", manifestJSON(known+1, program, "", "context"), "too_new"},
		{"for newer readers, of a shape this one cannot read", fmt.Sprintf(`{"min_reader_version": %d, "program": 5, "words": "x"}`, known+1), "too_new"},
		{"a key twice", manifestJSON(known, program, `, "program": "/opt/c/bin/d"`, "context"), "unparsable"}, // readers differ in which copy they keep
		{"a relative program", manifestJSON(known, "bin/c", "", "context"), "unparsable"},
		{"a word starting upper case", manifestJSON(known, program, "", "Context"), "unparsable"},
		{"a word with a hyphen", manifestJSON(known, program, "", "my-tool"), "unparsable"},
		{"a word in Chinese", manifestJSON(known, program, "", "上下文"), "unparsable"},
		{"a word starting with a digit", manifestJSON(known, program, "", "1st"), "unparsable"},
		{"a word with an upper-case letter inside", manifestJSON(known, program, "", "aB"), "unparsable"},
		{"an empty word", manifestJSON(known, program, "", ""), "unparsable"},
		{"a word twice", manifestJSON(known, program, "", "context", "a1", "context"), "unparsable"},
	} {
		if _, bad := contract.Decode([]byte(r.data)); !strings.HasPrefix(fmt.Sprint(bad), string(r.want)+": ") {
			t.Errorf("%s: %v; want %s\n%s", r.name, bad, r.want, r.data)
		}
	}
}

func TestTakeReadsTheDepthAndLeavesNeitherVariableBehind(t *testing.T) {
	for _, r := range []struct {
		env, rest []string
		depth     int
	}{
		{[]string{"A=1", contract.EnvDepth + "=3", "B=2", contract.EnvVersion + "=1", "C=x=y"}, []string{"A=1", "B=2", "C=x=y"}, 3},
		{[]string{"A=1", "B=2"}, []string{"A=1", "B=2"}, 0},
	} {
		if depth, rest := contract.Take(r.env); depth != r.depth || !slices.Equal(rest, r.rest) {
			t.Errorf("Take(%q) = %d, %q; want %d, %q", r.env, depth, rest, r.depth, r.rest)
		}
	}
}
