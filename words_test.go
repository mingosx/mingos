package mingos

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// The private list of words this public repository and its products must not
// hold, for the scan in repo_test.go.
//
// The format: one word per line, case ignored; a line starting with # is a
// comment (it may be indented); blank lines and spaces around a line do not
// count. A word holds no space of any kind (Unicode spaces and a byte order mark
// included). Any other line makes the whole list unusable: a line misread as a
// word would silently never match.

// word is one word of the list.
type word struct {
	Text string // lower case: every scan ignores case
	Line int    // its line in the list, for reports that never repeat the word
}

// parseWords reads the list's format. The error names the line, never a word.
func parseWords(data []byte) ([]word, error) {
	var out []word
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.ContainsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }) {
			return nil, fmt.Errorf("line %d of the word list is not one word", i+1)
		}
		out = append(out, word{strings.ToLower(line), i + 1})
	}
	return out, nil
}

// loadWords reads the list at path, which must be absolute, readable, of the
// format and hold a word. The error says which; it names neither a word
// nor the path.
func loadWords(path string) ([]word, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("the word list's path is not absolute")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, fmt.Errorf("the word list cannot be read: %w", err)
	}
	words, err := parseWords(data)
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, errors.New("the word list holds no word")
	}
	return words, nil
}

// Oracle: lists written by hand with made-up words, each edge of the format
// where an easy wrong reading differs, and the entries, or the refusal.
func TestWordListFormat(t *testing.T) {
	good := "# a comment\r\n\n   \n  # an indented comment\nZorblax\n  quuxfrob  \nwib#ble\n"
	want := []word{{Text: "zorblax", Line: 5}, {Text: "quuxfrob", Line: 6}, {Text: "wib#ble", Line: 7}}
	if got, err := parseWords([]byte(good)); err != nil || !slices.Equal(got, want) {
		t.Errorf("parseWords(good) = %+v, %v; want %+v", got, err, want)
	}
	if got, err := parseWords([]byte("# only comments\n\n")); err != nil || len(got) != 0 {
		t.Errorf("a list of comments and blank lines gave %+v, %v; want no word and no error", got, err)
	}
	for name, bad := range map[string]string{
		"two words on a line":         "zorb lax\n",
		"a good line, then a bad one": "zorblax\nquux frob\n",
		"a byte order mark":           "\ufeffzorblax\n",
		"a no-break space inside":     "zorb\u00a0lax\n",
		"an ideographic space inside": "zorb\u3000lax\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := parseWords([]byte(bad)); err == nil {
				t.Errorf("parseWords(%q) = %+v and no error; a line not of the format must make the list unusable", bad, got)
			}
		})
	}
}

// A list that cannot be read must not pass for one with nothing in it: the scan
// would be green and look for no word.
func TestWordListThatCannotBeUsedGivesAReason(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if words, err := loadWords(write("good.txt", "zorblax\n")); err != nil || len(words) != 1 {
		t.Fatalf("control: a good list gave %+v, %v", words, err)
	}
	rows := []struct {
		name, path, says string // says: what the error must name, to tell the rows apart
	}{
		{"not there", filepath.Join(dir, "missing.txt"), "cannot be read"},
		{"a directory", dir, "cannot be read"},
		{"relative path", "words_test.go", "absolute"}, // exists relative to the package directory: only the rule refuses it
		{"no word", write("empty.txt", "# nothing here\n\n"), "no word"},
		{"not of the format", write("bad.txt", "zorb lax\n"), "line 1"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			words, err := loadWords(r.path)
			if err == nil {
				t.Errorf("loadWords(%s) = %+v and no error; nothing can be judged with it", r.name, words)
			} else if !strings.Contains(err.Error(), r.says) {
				t.Errorf("loadWords(%s) error %q does not say %q", r.name, err, r.says)
			}
		})
	}
}
