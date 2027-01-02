package language

import "testing"

// Windows answers with a number. Taiwan's and Hong Kong's are Chinese as much as
// the mainland's. Oracle: Windows' published language identifiers.
func TestEveryChineseWindowsIsChinese(t *testing.T) {
	for id, want := range map[uint16]string{0x0804: "zh", 0x0404: "zh", 0x0c04: "zh", 0x0409: "en", 0x0411: "en", 0: "en"} {
		if got := fromWindows(id); got != want {
			t.Errorf("%#04x: %q; want %q", id, got, want)
		}
	}
}
