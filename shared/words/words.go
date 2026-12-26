// Package words reads the private list of words this public repository and
// its products must not hold, for the repository's own scan (repo_test.go).
//
// The format: one word per line, case ignored; a line starting with # is a
// comment (it may be indented); " !docs" after a word — one space, lower
// case — keeps it out of the check of the repository's top-level docs/;
// blank lines and spaces around a line do not count. A word holds no space
// of any kind (Unicode spaces and a byte order mark included). Any other
// line makes the whole list unusable: a line misread as a word would
// silently never match.
package words

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// marker is what follows a word kept out of docs/.
const marker = " !docs"

// Word is one word of the list.
type Word struct {
	Text       string // lower case: every scan ignores case
	Line       int    // its line in the list, for reports that never repeat the word
	DocsExempt bool   // " !docs" after the word: not checked under the repository's top-level docs/
}

// Parse reads the list's format. The error names the line, never a word.
func Parse(data []byte) ([]Word, error) {
	var out []Word
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		w := Word{Line: i + 1}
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

// Load reads the list at path, which must be absolute, readable, of the
// format and hold a word. The error says which; it names neither a word
// nor the path.
func Load(path string) ([]Word, error) {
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
	words, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, errors.New("the word list holds no word")
	}
	return words, nil
}
