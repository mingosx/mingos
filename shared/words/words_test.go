package words

// The one parse of the private word list (intent 2026-12-18 ②「私有词表两处解析
// 收成一处」; 测什么「同一份词表样本，测试侧与工具侧读出相同，代码里只剩一处解析」). The two
// tests below moved here from the repository's own scan (repo_test.go,
// where the list's format was first set), unchanged in what they judge:
// the same samples, the same entries or refusals.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	want := []Word{{Text: "zorblax", Line: 5}, {Text: "quuxfrob", DocsExempt: true, Line: 6}, {Text: "wib#ble", Line: 7}}
	if got, err := Parse([]byte(good)); err != nil || !slices.Equal(got, want) {
		t.Errorf("Parse(good) = %+v, %v; want %+v", got, err, want)
	}
	if got, err := Parse([]byte("# only comments\n\n")); err != nil || len(got) != 0 {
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
			if got, err := Parse([]byte(bad)); err == nil {
				t.Errorf("Parse(%q) = %+v and no error; a line not of the format must make the list unusable", bad, got)
			}
		})
	}
}

// [裁] 2026-12-15 06:16「给了却读不出，或读出零个词，记没处理完」(review r14 中1). Oracle:
// each way the given list can fail gives an error saying which (the
// repository's scan then skips — the entry's 'not processed'; the release
// tool refuses); a good list gives its words and no error.
func TestWordListThatCannotBeUsedGivesAReason(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if words, err := Load(write("good.txt", "zorblax\n")); err != nil || len(words) != 1 {
		t.Fatalf("control: a good list gave %+v, %v", words, err)
	}
	rows := []struct {
		name, path, says string // says: what the error must name, to tell the rows apart (review r15 低2)
	}{
		{"not there", filepath.Join(dir, "missing.txt"), "cannot be read"},
		{"a directory", dir, "cannot be read"},
		{"relative path", "words.go", "absolute"}, // exists relative to the package directory: only the rule refuses it
		{"no word", write("empty.txt", "# nothing here\n\n"), "no word"},
		{"not of the format", write("bad.txt", "zorb lax\n"), "line 1"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			words, err := Load(r.path)
			if err == nil {
				t.Errorf("Load(%s) = %+v and no error; nothing can be judged with it", r.name, words)
			} else if !strings.Contains(err.Error(), r.says) {
				t.Errorf("Load(%s) error %q does not say %q", r.name, err, r.says)
			}
		})
	}
}
