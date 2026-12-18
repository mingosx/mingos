// Package words reads the private list of words this public repository and
// its products must not hold: the one parse of its format, shared by the
// repository's own scan (repo_test.go) and the release tool.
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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/mingosx/mingos/shared/cli"
)

// marker is what follows a word kept out of docs/.
const marker = " !docs"

// readLimit bounds reading the list: a file is read at once; a list given
// on standard input (the path /dev/stdin) that nobody writes or closes
// would otherwise be waited on for ever.
const readLimit = 10 * time.Second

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

// Load reads the list at path, which must be absolute, readable within
// readLimit, of the format and hold a word. The error says which; it names
// neither a word nor the path.
func Load(path string) ([]Word, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("the word list's path is not absolute")
	}
	data, err := read(path)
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

// read reads the whole file at path within readLimit. Past it the reading
// is given up and left blocked; the caller ends soon after.
func read(path string) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	cli.Go(func() {
		f, err := os.Open(path)
		if err != nil {
			done <- result{nil, err}
			return
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		done <- result{data, err}
	})
	timer := time.NewTimer(readLimit)
	defer timer.Stop()
	select {
	case r := <-done:
		return r.data, r.err
	case <-timer.C:
		return nil, fmt.Errorf("nothing ended it within %v (standard input left open?); give the list in a file, or close the input after it", readLimit)
	}
}
