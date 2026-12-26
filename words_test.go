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
// comment (it may be indented); " !docs" after a word — one space, lower
// case — keeps it out of the check of the repository's top-level docs/;
// blank lines and spaces around a line do not count. A word holds no space
// of any kind (Unicode spaces and a byte order mark included). Any other
// line makes the whole list unusable: a line misread as a word would
// silently never match.

// marker is what follows a word kept out of docs/.
const marker = " !docs"

// word is one word of the list.
type word struct {
	Text       string // lower case: every scan ignores case
	Line       int    // its line in the list, for reports that never repeat the word
	DocsExempt bool   // " !docs" after the word: not checked under the repository's top-level docs/
}

// parseWords reads the list's format. The error names the line, never a word.
func parseWords(data []byte) ([]word, error) {
	var out []word
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		w := word{Line: i + 1}
		line, w.DocsExempt = strings.CutSuffix(line, marker)
		if line == "" || strings.ContainsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }) ||
			strings.Contains(strings.ToLower(line), strings.TrimSpace(marker)) {
			return nil, fmt.Errorf("line %d of the word list is not one word, optionally followed by %q", i+1, marker)
		}
		w.Text = strings.ToLower(line)
		out = append(out, w)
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

// The list's format (the dispatch of 2026-12-15:「格式：一行一个词，不分大小写；# 开头是
// 注释；词后带 " !docs" 的不扫 docs/；空行忽略」) and the edges the tester set then
// (review r14 中2, r15 低1: every edge, each where the right reading and an
// easy wrong one differ): spaces around a line do not count; a comment may
// be indented; the marker is exactly one space and lower case; a word holds
// no space of any kind (Unicode spaces and a byte order mark included); any
// other line makes the whole list unusable — a line misread as a word
// would silently never match. Oracle: lists written by hand with made-up
// words, and the entries — or the refusal — each gives.
func TestWordListFormat(t *testing.T) {
	good := "# a comment\r\n\n   \n  # an indented comment\nZorblax\n  quuxfrob !docs  \nwib#ble\n"
	want := []word{{Text: "zorblax", Line: 5}, {Text: "quuxfrob", DocsExempt: true, Line: 6}, {Text: "wib#ble", Line: 7}}
	if got, err := parseWords([]byte(good)); err != nil || !slices.Equal(got, want) {
		t.Errorf("parseWords(good) = %+v, %v; want %+v", got, err, want)
	}
	if got, err := parseWords([]byte("# only comments\n\n")); err != nil || len(got) != 0 {
		t.Errorf("a list of comments and blank lines gave %+v, %v; want no word and no error", got, err)
	}
	for name, bad := range map[string]string{
		"marker in upper case":           "zorblax !DOCS\n",
		"marker after a tab":             "zorblax\t!docs\n",
		"marker after two spaces":        "zorblax  !docs\n",
		"two words on a line":            "zorb lax\n",
		"the marker alone":               "!docs\n",
		"a good line, then a bad one":    "zorblax\nquux frob\n",
		"marker in upper case, no space": "zorblax!DOCS\n",
		"a byte order mark":              "\ufeffzorblax\n",
		"a no-break space inside":        "zorb\u00a0lax\n",
		"an ideographic space inside":    "zorb\u3000lax\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := parseWords([]byte(bad)); err == nil {
				t.Errorf("parseWords(%q) = %+v and no error; a line not of the format must make the list unusable", bad, got)
			}
		})
	}
}

// [裁] 2026-12-15 06:16「给了却读不出，或读出零个词，记没处理完」(review r14 中1). Oracle:
// each way the given list can fail gives an error saying which (the
// repository's scan is then red); a good list gives its words and no error.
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
		name, path, says string // says: what the error must name, to tell the rows apart (review r15 低2)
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
