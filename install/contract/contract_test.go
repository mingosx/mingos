package contract

// The release format's own checks (intent 2026-12-18「发布格式（发布页上有哪些文件、
// 怎么命名、校验和格式）加格式版本号」「发布格式文件 `FORMAT` 只写一个数（最低读者版本，现为
// 1），列进 `SHA256SUMS`」). The format is this package's: the release tool writes
// it, the installer reads it, both through the definitions tested here.

import (
	"slices"
	"testing"
)

// Intent 测什么「⑥发布格式…加格式版本号」:「`FORMAT` 的最低读者版本是 1」; 怎么做「编齐 8 个程序、
// 扫词表…出 `SHA256SUMS` 与发布格式文件 `FORMAT`」. Guards: a release that lists one
// file less or more than the format says — FORMAT left out of the list every
// writer and reader go by.
// Oracle: the ten names of a release written out by hand — two programs for
// each of the four systems the release holds (Windows with .exe), FORMAT and
// SHA256SUMS — sorted; and the file of the version is named FORMAT.
func TestAReleaseIsTheEightProgramsFormatAndSHA256SUMS(t *testing.T) {
	want := []string{
		"FORMAT",
		"SHA256SUMS",
		"mingos-install_darwin_arm64",
		"mingos-install_linux_amd64",
		"mingos-install_linux_arm64",
		"mingos-install_windows_amd64.exe",
		"mingos_darwin_arm64",
		"mingos_linux_amd64",
		"mingos_linux_arm64",
		"mingos_windows_amd64.exe",
	}
	if got := Files(); !slices.Equal(got, want) {
		t.Errorf("Files() = %q; want the ten files of a release %q", got, want)
	}
	if FormatName != "FORMAT" {
		t.Errorf("FormatName = %q; want FORMAT, the name README and the installer download and read", FormatName)
	}
}

// Intent 怎么做「发布格式文件 `FORMAT` 只写一个数（最低读者版本，现为 1）」; spec
// (/tmp/mingos-v010/spec.md §1, the tester's reading): the content is one
// decimal number, at least 1, followed by at most one newline; anything else
// is no format at all. Guards: a reader that takes a line it should refuse
// (a leading zero, spaces, a Windows line end, a second line) and so
// installs from a release whose version it never really read; or that
// refuses the plain "1" without its newline.
// Oracle: each row's bytes and the number — or the refusal — written out by
// hand.
func TestParseFormatReadsOneNumberAndRefusesEverythingElse(t *testing.T) {
	good := []struct {
		name string
		data string
		want int
	}{
		{"one with its newline is 1", "1\n", 1},
		{"one without a newline is 1", "1", 1},
		{"two with its newline is 2", "2\n", 2},
		{"a number of two digits is read whole", "12\n", 12},
	}
	for _, r := range good {
		t.Run(r.name, func(t *testing.T) {
			got, err := ParseFormat([]byte(r.data))
			if err != nil || got != r.want {
				t.Errorf("ParseFormat(%q) = %d, %v; want %d, no error", r.data, got, err, r.want)
			}
		})
	}
	bad := []struct{ name, data string }{
		{"empty is refused", ""},
		{"a newline alone is refused", "\n"},
		{"a leading zero is refused", "01\n"},
		{"zero is refused", "0\n"},
		{"a space before is refused", " 1\n"},
		{"a space after is refused", "1 \n"},
		{"a Windows line end is refused", "1\r\n"},
		{"two newlines are refused", "1\n\n"},
		{"a second line is refused", "1\n2\n"},
		{"a letter is refused", "x\n"},
		{"a minus sign is refused", "-1\n"},
		{"a plus sign is refused", "+1\n"},
	}
	for _, r := range bad {
		t.Run(r.name, func(t *testing.T) {
			if got, err := ParseFormat([]byte(r.data)); err == nil {
				t.Errorf("ParseFormat(%q) = %d and no error; want an error: it is not one number", r.data, got)
			}
		})
	}
}
