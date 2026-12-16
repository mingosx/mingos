// Package words reads the private list of words no product may hold and
// finds them, and the build machine's paths, in a product.
//
// The list's format is the one the repository's own scan reads
// (repo_test.go, parseWordList): one word per line, case ignored; a line
// starting with # is a comment; " !docs" after a word only keeps it out of
// the repository's docs/, which a product has none of, so here it is read
// and dropped; blank lines and spaces around a line do not count; any
// other line makes the whole list unusable.
package words

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// marker is what follows a word kept out of docs/.
const marker = " !docs"

// word is one word of the list, lower case, with its line.
type word struct {
	text string
	line int
}

// List is the words of the list.
type List struct{ words []word }

// Load reads the list at path, which must be absolute, readable, of the
// format and hold a word. The error says which, never a word.
func Load(path string) (List, error) {
	if !filepath.IsAbs(path) {
		return List{}, fmt.Errorf("%q is not an absolute path", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return List{}, err
	}
	l, err := parse(data)
	if err != nil {
		return List{}, err
	}
	if len(l.words) == 0 {
		return List{}, fmt.Errorf("the list holds no word")
	}
	return l, nil
}

func parse(data []byte) (List, error) {
	var l List
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, _ = strings.CutSuffix(line, marker)
		if line == "" || strings.ContainsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF /* a byte order mark */ }) ||
			strings.Contains(strings.ToLower(line), strings.TrimSpace(marker)) {
			return List{}, fmt.Errorf("line %d of the list is not one word, optionally followed by %q", i+1, marker)
		}
		l.words = append(l.words, word{text: strings.ToLower(line), line: i + 1})
	}
	return l, nil
}

// Finding is what one product holds that no product may: the list's lines
// whose word it holds (the words themselves are never repeated) and the
// paths of Paths it holds, named by what they are.
type Finding struct {
	File  string   `json:"file"`
	Lines []int    `json:"list_lines,omitempty"`
	Paths []string `json:"paths,omitempty"`
}

// Path is a path no product may hold, and how a report names it
// (a home directory names its owner, so it is not repeated).
type Path struct {
	Text string
	Name string
}

// Find reports what content, the product file, holds: a word of the list
// or one of paths, in any case (a file system that ignores case reads
// /users/ as /Users/). ok is false when it holds nothing.
func (l List) Find(file string, content []byte, paths []Path) (f Finding, ok bool) {
	f.File = file
	lower := bytes.ToLower(content)
	for _, w := range l.words {
		if bytes.Contains(lower, []byte(w.text)) {
			f.Lines = append(f.Lines, w.line)
		}
	}
	for _, p := range paths {
		if p.Text != "" && bytes.Contains(lower, bytes.ToLower([]byte(p.Text))) {
			f.Paths = append(f.Paths, p.Name)
		}
	}
	return f, len(f.Lines)+len(f.Paths) > 0
}
