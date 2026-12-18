// Package words reads the private list of words this public repository and
// its products must not hold: the one parse of its format, shared by the
// repository's own scan (repo_test.go) and the release tool.
//
// Stub (intent 2026-12-18 ②「私有词表两处解析收成一处」): the tests define it;
// the implementation is still to be written.
package words

// Word is one word of the list.
type Word struct {
	Text       string // lower case: every scan ignores case
	Line       int    // its line in the list, for reports that never repeat the word
	DocsExempt bool   // " !docs" after the word: not checked under the repository's top-level docs/
}

// Parse reads the list's format.
//
// Stub: no logic yet.
func Parse(data []byte) ([]Word, error) { return nil, nil }

// Load reads the list at path, which must be absolute, readable, of the
// format and hold a word.
//
// Stub: no logic yet.
func Load(path string) ([]Word, error) { return nil, nil }
